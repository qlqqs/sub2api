package admin

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/oauthimport"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *OpenAIOAuthHandler) SetAutoRelogin(s *service.AutoReloginService) { h.autoRelogin = s }
func (h *OpenAIOAuthHandler) autoReloginAccount(c *gin.Context) (int64, bool) {
	if _, ok := importOwner(c); !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 || h.autoRelogin == nil {
		response.BadRequest(c, "自动重新登录不可用")
		return 0, false
	}
	a, err := h.adminService.GetAccount(c.Request.Context(), id)
	if err != nil || a == nil || a.Platform != service.PlatformOpenAI || a.Type != service.AccountTypeOAuth || a.IsShadow() || a.IsOpenAIPersonalAccessToken() {
		response.BadRequest(c, "请选择 OpenAI OAuth 普通账号")
		return 0, false
	}
	return id, true
}
func (h *OpenAIOAuthHandler) GetAutoRelogin(c *gin.Context) {
	id, ok := h.autoReloginAccount(c)
	if !ok {
		return
	}
	result, err := h.autoRelogin.Get(c.Request.Context(), id)
	if err != nil {
		response.Error(c, 503, "无法读取自动重新登录状态")
		return
	}
	response.Success(c, result)
}
func (h *OpenAIOAuthHandler) SaveAutoRelogin(c *gin.Context) {
	id, ok := h.autoReloginAccount(c)
	if !ok {
		return
	}
	var req struct {
		Enabled *bool  `json:"enabled"`
		Text    string `json:"text"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 16*1024)
	if c.ShouldBindJSON(&req) != nil || req.Enabled == nil {
		response.BadRequest(c, "参数无效")
		return
	}
	var entry *oauthimport.Entry
	if *req.Enabled && req.Text != "" {
		rows, err := oauthimport.Parse(req.Text)
		if err != nil || len(rows) != 1 {
			response.BadRequest(c, "请填写该账号的一行登录资料")
			return
		}
		entry = &rows[0]
	}
	result, err := h.autoRelogin.Configure(c.Request.Context(), id, *req.Enabled, entry)
	if errors.Is(err, service.ErrAutoReloginWorkspace) {
		response.BadRequest(c, err.Error())
		return
	}
	if err != nil {
		response.BadRequest(c, "配置失败，请检查账号邮箱、固定代理和登录资料")
		return
	}
	response.Success(c, result)
}
