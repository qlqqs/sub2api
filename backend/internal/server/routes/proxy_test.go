package routes

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestNativeProxyStepUp(t *testing.T) {
	router := gin.New()
	h := &handler.Handlers{Admin: &handler.AdminHandlers{ProxyGroups: admin.NewProxyGroupHandler(nil)}}
	registerProxyGroupRoutes(router.Group("/admin"), h, func(c *gin.Context) { c.AbortWithStatus(http.StatusForbidden) })
	for _, route := range []string{
		"PUT proxy-groups", "DELETE proxy-groups/3", "PUT proxy-groups/3/nodes",
		"DELETE proxy-groups/3/nodes/4", "POST proxy-groups/3/nodes/4/reset",
		"POST proxy-groups/3/nodes/4/test", "PUT inference-exits",
	} {
		method, path, _ := strings.Cut(route, " ")
		resp := httptest.NewRecorder()
		router.ServeHTTP(resp, httptest.NewRequest(method, "/admin/"+path, nil))
		require.Equal(t, http.StatusForbidden, resp.Code, route)
	}
}
