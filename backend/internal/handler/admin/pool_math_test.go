package admin

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type poolMathHandlerStore struct {
	service.PoolMathStore
	settings service.PoolSettings
}

func (s *poolMathHandlerStore) Settings(context.Context) (service.PoolSettings, error) {
	return s.settings, nil
}
func (s *poolMathHandlerStore) UpdateSettings(_ context.Context, value service.PoolSettings) error {
	s.settings = value
	return nil
}
func (s *poolMathHandlerStore) History(_ context.Context, ids []int64, _ bool) (map[int64][]service.PoolMathResult, error) {
	return map[int64][]service.PoolMathResult{ids[0]: {}}, nil
}

func TestPoolMathAdminSettingsAndHistory(t *testing.T) {
	store := &poolMathHandlerStore{}
	h := &OpenAIOAuthHandler{poolMath: &service.PoolMathService{Store: store}}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		if c.GetHeader("X-Test-Admin") != "" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 5})
		}
	})
	router.GET("/pool-settings", h.GetPoolSettings)
	router.PUT("/pool-settings", h.SavePoolSettings)
	router.POST("/pool-math-history", h.PoolMathHistory)
	call := func(method, path, body string, authenticated bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if authenticated {
			req.Header.Set("X-Test-Admin", "yes")
		}
		out := httptest.NewRecorder()
		router.ServeHTTP(out, req)
		return out
	}
	require.Equal(t, 403, call("GET", "/pool-settings", "", false).Code)
	for _, bad := range []string{`{"poll_minutes":5,"math_enabled":false,"questions":[{"question":"3*3","expected_answer":"9"}]}`, `{"math_enabled":true,"auto_relogin_enabled":false,"poll_minutes":0,"question":"a","expected_answer":"b"}`} {
		require.Equal(t, 400, call("PUT", "/pool-settings", bad, true).Code)
	}
	changed := call("PUT", "/pool-settings", `{"math_enabled":true,"auto_relogin_enabled":false,"poll_minutes":3,"questions":[{"question":"3*3","expected_answer":"9"},{"question":"2*2","expected_answer":"4"}]}`, true)
	require.Equal(t, 200, changed.Code)
	body := call("GET", "/pool-settings", "", true).Body.String()
	require.Equal(t, "9", gjson.Get(body, "data.expected_answer").String())
	require.Equal(t, "4", gjson.Get(body, "data.questions.1.expected_answer").String())
	changed = call("PUT", "/pool-settings", `{"math_enabled":true,"auto_relogin_enabled":false,"poll_minutes":2,"math_model":"custom-model","math_reasoning_effort":"high","question":"q","expected_answer":"a"}`, true)
	require.Equal(t, 200, changed.Code)
	require.Equal(t, "custom-model", store.settings.MathModel)
	require.Equal(t, "high", store.settings.MathReasoningEffort)
	// Old clients may edit other settings without clearing the newly configured model.
	changed = call("PUT", "/pool-settings", `{"math_enabled":true,"auto_relogin_enabled":false,"poll_minutes":4,"question":"q","expected_answer":"a"}`, true)
	require.Equal(t, 200, changed.Code)
	require.Equal(t, "custom-model", store.settings.MathModel)
	require.Equal(t, "high", store.settings.MathReasoningEffort)
	for _, model := range []string{"", "bad model", "gpt-image-2"} {
		body := `{"math_enabled":true,"auto_relogin_enabled":false,"poll_minutes":2,"math_model":"` + model + `","math_reasoning_effort":"low","question":"q","expected_answer":"a"}`
		require.Equal(t, 400, call("PUT", "/pool-settings", body, true).Code)
	}
	require.Equal(t, 400, call("POST", "/pool-math-history", `{"account_ids":[0]}`, true).Code)
	history := call("POST", "/pool-math-history", `{"account_ids":[8]}`, true)
	require.Equal(t, 200, history.Code)
	require.Equal(t, "[]", gjson.Get(history.Body.String(), "data.8").Raw)
	summary := call("POST", "/pool-math-history", `{"account_ids":[8],"summary_only":true}`, true)
	require.Equal(t, 200, summary.Code)
	require.Equal(t, "[]", gjson.Get(summary.Body.String(), "data.8").Raw)
	window := call("POST", "/pool-math-history", `{"account_ids":[8],"summary_only":true,"include_window":true}`, true)
	require.Equal(t, 200, window.Code)
	require.Equal(t, "[]", gjson.Get(window.Body.String(), "data.history.8").Raw)
	require.Equal(t, int64(4), gjson.Get(window.Body.String(), "data.poll_minutes").Int())
	require.NotEmpty(t, gjson.Get(window.Body.String(), "data.server_time").String())

}
