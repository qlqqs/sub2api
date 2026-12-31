package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/gin-gonic/gin"
)

type schedulingControlProbeKey struct{}

// Reuse the native account test, requiring its explicit successful terminal
// event. An empty response or a disconnected stream never recovers an account.
func (s *AccountTestService) probeSchedulingControlAccount(ctx context.Context, id int64, model string) bool {
	account, err := s.accountRepo.GetByID(ctx, id)
	if err != nil || !s.backgroundProbeEligible(ctx, account, model, true) {
		return false
	}
	ctx = context.WithValue(ctx, schedulingControlProbeKey{}, true)
	writer := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(writer)
	c.Request = (&http.Request{}).WithContext(ctx)
	c.Set(accountTestBackgroundKey, true)
	if err := s.TestAccountConnection(c, id, model, "", AccountTestModeDefault); err != nil || ctx.Err() != nil {
		return false
	}
	return schedulingControlProbeSucceeded(writer.Body.String())
}
func schedulingControlProbeSucceeded(body string) bool {
	complete := false
	for _, line := range strings.Split(body, "\n") {
		raw, ok := strings.CutPrefix(strings.TrimSpace(line), "data: ")
		if !ok {
			continue
		}
		var event TestEvent
		if json.Unmarshal([]byte(raw), &event) != nil {
			continue
		}
		if event.Type == "error" {
			return false
		}
		if event.Type == "test_complete" {
			complete = event.Success
		}
	}
	return complete
}
