package admin

import (
	"log/slog"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type ProxyGroupHandler struct{ groups *service.ProxyGroupService }

func NewProxyGroupHandler(groups *service.ProxyGroupService) *ProxyGroupHandler {
	return &ProxyGroupHandler{groups: groups}
}

func proxyParam(c *gin.Context, key string) int64 {
	id, _ := strconv.ParseInt(c.Param(key), 10, 64)
	return id
}

func proxyResult(c *gin.Context, err error, data any) {
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	slog.Info("inference proxy admin", "operator", subject.UserID, "action", c.Request.Method+" "+c.FullPath(), "group", proxyParam(c, "group"), "node", proxyParam(c, "node"), "success", err == nil)
	if !response.ErrorFrom(c, err) {
		response.Success(c, data)
	}
}

func proxyInput(c *gin.Context, dst any) bool {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20)
	if c.ShouldBindJSON(dst) != nil {
		response.BadRequest(c, "无效的代理组参数")
		return false
	}
	return true
}

func (h *ProxyGroupHandler) ListProxyGroups(c *gin.Context) {
	groups, err := h.groups.List(c.Request.Context())
	if !response.ErrorFrom(c, err) {
		response.Success(c, groups)
	}
}

func (h *ProxyGroupHandler) SaveProxyGroup(c *gin.Context) {
	var input struct {
		ID       int64  `json:"id"`
		Name     string `json:"name" binding:"required"`
		Notes    string `json:"notes"`
		Enabled  *bool  `json:"enabled" binding:"required"`
		Revision int64  `json:"revision"`
	}
	if !proxyInput(c, &input) {
		return
	}
	g := service.ProxyGroup{ID: input.ID, Name: input.Name, Notes: input.Notes, Enabled: *input.Enabled, Revision: input.Revision}
	err := h.groups.SaveGroup(c.Request.Context(), &g)
	proxyResult(c, err, gin.H{"id": g.ID, "revision": g.Revision})
}

func (h *ProxyGroupHandler) DeleteProxyGroup(c *gin.Context) {
	rev, _ := strconv.ParseInt(c.Query("revision"), 10, 64)
	err := h.groups.DeleteGroup(c.Request.Context(), proxyParam(c, "group"), rev)
	proxyResult(c, err, gin.H{"deleted": true})
}

func (h *ProxyGroupHandler) SaveProxyNodes(c *gin.Context) {
	var input struct {
		Revision int64                    `json:"revision" binding:"gt=0"`
		Nodes    []service.ProxyNodeInput `json:"nodes" binding:"required,min=1,max=500"`
	}
	if !proxyInput(c, &input) {
		return
	}
	err := h.groups.SaveNodes(c.Request.Context(), proxyParam(c, "group"), input.Revision, input.Nodes)
	proxyResult(c, err, gin.H{"saved": len(input.Nodes)})
}

func (h *ProxyGroupHandler) RemoveProxyNode(c *gin.Context) {
	rev, _ := strconv.ParseInt(c.Query("revision"), 10, 64)
	err := h.groups.RemoveNode(c.Request.Context(), proxyParam(c, "group"), proxyParam(c, "node"), rev, c.Request.Method == http.MethodPost)
	proxyResult(c, err, gin.H{"updated": true})
}

func (h *ProxyGroupHandler) TestProxyNode(c *gin.Context) {
	latency, err := h.groups.Test(c.Request.Context(), proxyParam(c, "group"), proxyParam(c, "node"))
	proxyResult(c, err, gin.H{"latency_ms": latency})
}

func (h *ProxyGroupHandler) InferenceExits(c *gin.Context) {
	var input struct {
		AccountIDs []int64 `json:"account_ids" binding:"required,min=1,max=5000,unique,dive,gt=0"`
		GroupID    *int64  `json:"group_id"`
	}
	if !proxyInput(c, &input) {
		return
	}
	if c.Request.Method == http.MethodPut {
		if input.GroupID == nil {
			response.BadRequest(c, "请选择推理出口")
			return
		}
		err := h.groups.SetProxyAssignments(c.Request.Context(), input.AccountIDs, *input.GroupID)
		proxyResult(c, err, gin.H{"updated": true})
		return
	}
	result, err := h.groups.ProxyAssignments(c.Request.Context(), input.AccountIDs)
	if !response.ErrorFrom(c, err) {
		response.Success(c, result)
	}
}
