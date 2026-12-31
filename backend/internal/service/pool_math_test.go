//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	policy "github.com/Wei-Shaw/sub2api/pkg/schedulingcontrol"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type poolMathTestUpstream queuedHTTPUpstream

func (u *poolMathTestUpstream) Do(req *http.Request, proxy string, id int64, concurrency int) (*http.Response, error) {
	return (*queuedHTTPUpstream)(u).DoWithTLS(req, proxy, id, concurrency, nil)
}
func (u *poolMathTestUpstream) DoWithTLS(req *http.Request, proxy string, id int64, concurrency int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	return (*queuedHTTPUpstream)(u).DoWithTLS(req, proxy, id, concurrency, profile)
}

func TestPoolMathProbeUsesActualAnswerAndQuestion(t *testing.T) {
	for _, tt := range []struct {
		name       string
		events     string
		httpStatus int
		status     string
		answer     string
	}{
		{"success", "data: {\"type\":\"response.reasoning_text.delta\",\"delta\":\"55\"}\n\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"1\"}\n\ndata: {\"type\":\"response.output_text.delta\",\"delta\":\"8\"}\n\ndata: {\"type\":\"response.completed\"}\n\n", 200, "normal", "18"},
		{"wrong", "data: {\"type\":\"response.completed\",\"response\":{\"output_text\":\"81\"}}\n\n", 200, "degraded", "81"},
		{"dropped", "data: {\"type\":\"response.output_text.delta\",\"delta\":\"18\"}\n\n", 200, "inconclusive", ""},
		{"incomplete", "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"incomplete\",\"output_text\":\"9\"}}\n\n", 200, "inconclusive", ""},
		{"empty", "data: {\"type\":\"response.completed\"}\n\n", 200, "inconclusive", ""},
		{"error", "failed", 503, "inconclusive", ""},
		{"credential echo", `data: {"type":"response.completed","response":{"output_text":"Bearer unit-test"}}` + "\n\n", 200, "inconclusive", ""},
		{"auth error body", "unit-test", 401, "inconclusive", ""},
		{"rate limit", "unit-test", 429, "inconclusive", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Concurrency: 1, Credentials: map[string]any{"access_token": "unit-test"}}
			repo := &openAIAccountTestRepo{}
			repo.accountsByID = map[int64]*Account{8: a}
			wire := &poolMathTestUpstream{responses: []*http.Response{newJSONResponse(tt.httpStatus, tt.events)}}
			svc := &AccountTestService{accountRepo: repo, httpUpstream: wire, openaiGatewayService: &OpenAIGatewayService{httpUpstream: wire}}
			job := PoolMathJob{AccountID: 8, PoolMathQuestion: PoolMathQuestion{"6*3", "18"}}
			status, ans := svc.probePoolMath(t.Context(), &job)
			require.Equal(t, tt.status, status)
			require.Equal(t, tt.answer, ans)
			require.Equal(t, "gpt-6.3-astra", job.Model)
			require.Equal(t, "low", job.ReasoningEffort)
			if tt.status == "inconclusive" {
				require.NotEmpty(t, job.Reason)
			}
			if tt.httpStatus != 200 {
				require.Equal(t, "upstream_http_error", job.Reason)
				require.Equal(t, tt.httpStatus, job.HTTPStatus)
			}
			require.Empty(t, repo.setErrorMsg)
			require.Len(t, wire.requests, 1)
			body, err := io.ReadAll(wire.requests[0].Body)
			require.NoError(t, err)
			require.True(t, strings.HasPrefix(gjson.GetBytes(body, "input.0.content.0.text").String(), "6*3\n"))
			require.False(t, gjson.GetBytes(body, "store").Bool())
			require.Equal(t, "gpt-6.3-astra", gjson.GetBytes(body, "model").String())
			require.Equal(t, "low", gjson.GetBytes(body, "reasoning.effort").String())
		})
	}
}

func TestPoolMathSkipsDisabledAccountBeforeUpstream(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		schedulable  bool
		cooldown     bool
	}{
		{"manual pause", StatusActive, false, false}, {"account error", StatusError, true, false}, {"rate limit", StatusActive, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: tc.status, Schedulable: tc.schedulable}
			if tc.cooldown {
				until := time.Now().Add(6 * 24 * time.Hour)
				a.RateLimitResetAt = &until
			}
			repo := &openAIAccountTestRepo{}
			repo.accountsByID = map[int64]*Account{8: a}
			upstream := &poolMathTestUpstream{}
			svc := &AccountTestService{accountRepo: repo, httpUpstream: upstream, openaiGatewayService: &OpenAIGatewayService{httpUpstream: upstream}}
			status, answer := svc.probePoolMath(t.Context(), &PoolMathJob{AccountID: 8})
			require.Equal(t, "skipped", status)
			require.Empty(t, answer)
			require.Empty(t, upstream.requests)
		})
	}
}

func TestPoolMathHTTPDiagnosticsNeverRetainProviderText(t *testing.T) {
	for _, tc := range []struct{ body, reason string }{
		{`{"detail":"The model is not supported when using this account"}`, "model_unavailable"},
		{`{"error":{"code":"model_not_found","message":"Model does not exist"}}`, "model_unavailable"},
		{`{"detail":"Instructions must be provided"}`, "instructions_rejected"},
		{`{"error":{"message":"Invalid zstd compression"}}`, "encoding_rejected"},
		{`{"detail":"Store must be set to false"}`, "storage_rejected"},
		{`{"error":{"message":"Failed to parse body"}}`, "payload_rejected"},
		{`{"error":{"code":"unsupported_parameter"}}`, "parameter_rejected"},
		{`{"detail":"Bearer synthetic-secret"}`, "upstream_http_error"},
	} {
		require.Equal(t, tc.reason, poolMathHTTPReason([]byte(tc.body)))
	}
}

func TestPoolMathFollowsNativeAvailability(t *testing.T) {
	future := time.Now().Add(6 * 24 * time.Hour)
	past := time.Now().Add(-time.Hour)
	for _, tc := range []struct {
		name    string
		update  func(*Account)
		allowed bool
	}{
		{"normal", func(a *Account) {}, true},
		{"new system error", func(a *Account) { a.Status = "future-system-error" }, false},
		{"429", func(a *Account) { a.RateLimitResetAt = &future }, false},
		{"429 recovered", func(a *Account) { a.RateLimitResetAt = &past }, true},
		{"overloaded", func(a *Account) { a.OverloadUntil = &future }, false},
		{"temporary pause", func(a *Account) { a.TempUnschedulableUntil = &future }, false},
		{"expired", func(a *Account) { a.ExpiresAt = &past; a.AutoPauseOnExpired = true }, false},
		{"quota threshold", func(a *Account) {
			a.Extra = map[string]any{"codex_5h_used_percent": 96.0, "auto_pause_5h_threshold": 0.95}
		}, false},
		{"model cooldown", func(a *Account) {
			a.Extra = map[string]any{"model_rate_limits": map[string]any{DefaultPoolMathModel: map[string]any{"rate_limit_reset_at": future.Format(time.RFC3339)}}}
		}, false},
		{"unsupported model", func(a *Account) {
			a.Credentials = map[string]any{"model_mapping": map[string]any{"gpt-6.2-sol": "gpt-6.2-sol"}}
		}, false},
		{"math degraded", func(a *Account) { a.Extra = map[string]any{PoolMathStatusExtraKey: "degraded"} }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true}
			tc.update(a)
			svc := &AccountTestService{openaiGatewayService: &OpenAIGatewayService{}}
			require.Equal(t, tc.allowed, svc.poolMathProbeEligible(t.Context(), a, DefaultPoolMathModel))
			if tc.name == "math degraded" {
				require.True(t, a.poolMathDegraded(), "probe must not modify shared account state")
			}
		})
	}
}

type poolMathTickStore struct {
	PoolMathStore
	finished string
}

func (r *poolMathTickStore) ClaimMath(context.Context) (*PoolMathJob, error) {
	return &PoolMathJob{AccountID: 8, RequestedModel: DefaultPoolMathModel}, nil
}
func (r *poolMathTickStore) FinishMath(_ context.Context, _ *PoolMathJob, status, answer string) ([]int64, error) {
	r.finished = status
	return nil, nil
}
func TestPoolMathRechecksNativeStateAfterProbe(t *testing.T) {
	a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true}
	repo := &openAIAccountTestRepo{}
	repo.accountsByID = map[int64]*Account{8: a}
	tester := &AccountTestService{accountRepo: repo, openaiGatewayService: &OpenAIGatewayService{}}
	store := &poolMathTickStore{}
	svc := &PoolMathService{Store: store, accounts: repo, eligible: tester.poolMathProbeEligible, probe: func(context.Context, *PoolMathJob) (string, string) {
		future := time.Now().Add(time.Hour)
		a.RateLimitResetAt = &future
		return "normal", "29"
	}}
	worked, err := svc.tick(t.Context())
	require.NoError(t, err)
	require.True(t, worked)
	require.Equal(t, "skipped", store.finished)
}

func TestPoolMathUsesConfiguredModelAndEffort(t *testing.T) {
	a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Credentials: map[string]any{"access_token": "synthetic-token", "model_mapping": map[string]any{"custom-model": "gpt-6.2-sol"}}}
	repo := &openAIAccountTestRepo{}
	repo.accountsByID = map[int64]*Account{8: a}
	upstream := &poolMathTestUpstream{responses: []*http.Response{newJSONResponse(200, "data: {\"type\":\"response.completed\",\"response\":{\"output_text\":\"29\"}}\n\n")}}
	svc := &AccountTestService{accountRepo: repo, httpUpstream: upstream, openaiGatewayService: &OpenAIGatewayService{httpUpstream: upstream}}
	job := &PoolMathJob{AccountID: 8, RequestedModel: "custom-model", ReasoningEffort: "medium", PoolMathQuestion: PoolMathQuestion{"question", "29"}}
	status, answer := svc.probePoolMath(t.Context(), job)
	require.Equal(t, "normal", status)
	require.Equal(t, "29", answer)
	body, err := io.ReadAll(upstream.requests[0].Body)
	require.NoError(t, err)
	require.Equal(t, "gpt-6.2-sol", gjson.GetBytes(body, "model").String())
	require.Equal(t, "medium", gjson.GetBytes(body, "reasoning.effort").String())
}

func TestPoolMathNew429UsesNativeCooldown(t *testing.T) {
	response := newJSONResponse(http.StatusTooManyRequests, `{"error":{"type":"usage_limit_reached","message":"synthetic limit"}}`)
	response.Header.Set("x-codex-primary-used-percent", "100")
	response.Header.Set("x-codex-primary-reset-after-seconds", "604800")
	response.Header.Set("x-codex-primary-window-minutes", "10080")
	a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, Credentials: map[string]any{"access_token": "synthetic-token"}}
	repo := &openAIAccountTestRepo{}
	repo.accountsByID = map[int64]*Account{8: a}
	upstream := &poolMathTestUpstream{responses: []*http.Response{response}}
	svc := &AccountTestService{accountRepo: repo, httpUpstream: upstream, openaiGatewayService: &OpenAIGatewayService{httpUpstream: upstream}}
	job := &PoolMathJob{AccountID: 8}
	status, _ := svc.probePoolMath(t.Context(), job)
	require.Equal(t, "inconclusive", status)
	require.Equal(t, 429, job.HTTPStatus)
	require.Equal(t, a.ID, repo.rateLimitedID)
	require.NotNil(t, a.RateLimitResetAt)
	require.True(t, a.RateLimitResetAt.After(time.Now().Add(6*24*time.Hour)))
	status, _ = svc.probePoolMath(t.Context(), &PoolMathJob{AccountID: 8})
	require.Equal(t, "skipped", status)
	require.Len(t, upstream.requests, 1)
}

func TestPoolMathRequiresNativeGroupAdmission(t *testing.T) {
	control := &SchedulingControlService{}
	control.groups.Store(&schedulingGroupSnapshot{pluginID: 1, groups: map[int64]map[int64]policy.Patch{
		10: {8: {ID: 8, Schedulable: false}}, 20: {8: {ID: 8, Schedulable: true}},
	}})
	gateway := &OpenAIGatewayService{schedulingControl: control}
	svc := &AccountTestService{openaiGatewayService: gateway}
	a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, GroupIDs: []int64{10}}
	require.False(t, svc.poolMathProbeEligible(t.Context(), a, DefaultPoolMathModel))
	a.GroupIDs = []int64{10, 20}
	require.True(t, svc.poolMathProbeEligible(t.Context(), a, DefaultPoolMathModel))
}

func TestPoolMathMissingNativeSchedulerDoesNotRequest(t *testing.T) {
	a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true}
	require.False(t, (&AccountTestService{}).poolMathProbeEligible(t.Context(), a, DefaultPoolMathModel))
}

func TestPoolMathFollowsRuntimeModelAdmission(t *testing.T) {
	gateway := &OpenAIGatewayService{}
	svc := &AccountTestService{openaiGatewayService: gateway}
	a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true}
	require.True(t, svc.poolMathProbeEligible(t.Context(), a, DefaultPoolMathModel))
	gateway.recordOpenAIAccountModelTransientFailure(a, DefaultPoolMathModel, time.Now())
	gateway.recordOpenAIAccountModelTransientFailure(a, DefaultPoolMathModel, time.Now())
	require.False(t, svc.poolMathProbeEligible(t.Context(), a, DefaultPoolMathModel))
	gateway.clearOpenAIAccountModelTransientState(a.ID, DefaultPoolMathModel)
	require.True(t, svc.poolMathProbeEligible(t.Context(), a, DefaultPoolMathModel))
}

func TestAuditDegradedAccountCanReturnToMathChecks(t *testing.T) {
	a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: true, GroupIDs: []int64{10}, Extra: map[string]any{PoolMathStatusExtraKey: "degraded"}}
	req := policy.Request{Config: policy.Config{}, Groups: []policy.Group{{ID: 10, AccountIDs: []int64{8}}}, Accounts: []policy.Account{{ID: 8, Available: true, MathStatus: "degraded", BaseLoadFactor: 1}}}
	plan, err := policy.Evaluate(req)
	require.NoError(t, err)
	snapshot, err := validateGroupPlan(1, req, plan)
	require.NoError(t, err)
	control := &SchedulingControlService{}
	control.groups.Store(snapshot)
	svc := &AccountTestService{openaiGatewayService: &OpenAIGatewayService{schedulingControl: control}}
	require.True(t, a.IsSchedulable())
	require.True(t, svc.poolMathProbeEligible(t.Context(), a, DefaultPoolMathModel), "a healthy native account with a historical wrong answer needs a recovery path")
}

func TestAuditFaultProbeHonorsNativeAvailability(t *testing.T) {
	for _, tc := range []struct {
		name, status          string
		schedulable, cooldown bool
	}{
		{"manual_pause", StatusActive, false, false},
		{"native_error", StatusError, true, false},
		{"native_429", StatusActive, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: tc.status, Schedulable: tc.schedulable, Concurrency: 1, Credentials: map[string]any{"access_token": "synthetic-only"}}
			if tc.cooldown {
				until := time.Now().Add(6 * 24 * time.Hour)
				a.RateLimitResetAt = &until
			}
			repo := &openAIAccountTestRepo{}
			repo.accountsByID = map[int64]*Account{8: a}
			wire := &poolMathTestUpstream{responses: []*http.Response{newJSONResponse(200, "data: {\"type\":\"response.completed\",\"response\":{\"output_text\":\"ok\"}}\n\n")}}
			svc := &AccountTestService{accountRepo: repo, httpUpstream: wire, openaiGatewayService: &OpenAIGatewayService{httpUpstream: wire}}
			svc.probeSchedulingControlAccount(t.Context(), 8, DefaultPoolMathModel)
			require.Empty(t, wire.requests, "automatic recovery probe must honor native admission")
		})
	}
}

type nativePauseProbeStore struct {
	SchedulingControlStore
	owns bool
}

func (s *nativePauseProbeStore) RecoveryAccount(_ context.Context, a *Account) (*Account, error) {
	copy := *a
	if s.owns {
		copy.Schedulable = true
	}
	return &copy, nil
}
func TestNativePluginPauseRecoveryKeepsSystemGates(t *testing.T) {
	group := int64(10)
	for _, tc := range []struct {
		name   string
		owns   bool
		modify func(*Account)
		want   bool
	}{
		{"plugin pause", true, func(*Account) {}, true},
		{"manual pause", false, func(*Account) {}, false},
		{"native error", true, func(a *Account) { a.Status = StatusError }, false},
		{"native rate limit", true, func(a *Account) { until := time.Now().Add(time.Hour); a.RateLimitResetAt = &until }, false},
		{"model unavailable", true, func(a *Account) {
			a.Credentials = map[string]any{"model_mapping": map[string]any{"other-model": "other-model"}}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := &Account{ID: 8, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive, Schedulable: false, GroupIDs: []int64{group}, Extra: map[string]any{PoolMathStatusExtraKey: "degraded"}}
			tc.modify(account)
			control := &SchedulingControlService{store: &nativePauseProbeStore{owns: tc.owns}}
			control.groups.Store(&schedulingGroupSnapshot{groups: map[int64]map[int64]policy.Patch{group: {8: {ID: 8, Schedulable: false}}}})
			tester := &AccountTestService{openaiGatewayService: &OpenAIGatewayService{schedulingControl: control}}
			require.Equal(t, tc.want, tester.poolMathProbeEligible(t.Context(), account, DefaultPoolMathModel))
			require.False(t, account.Schedulable, "recovery never opens the real account switch")
		})
	}
}
