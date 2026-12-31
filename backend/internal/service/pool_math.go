package service

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
)

const poolMathProbeContextKey = "pool_math_probe"
const poolMathProbeReasonKey = "pool_math_probe_reason"
const poolMathHTTPStatusKey = "pool_math_http_status"
const poolMathReasoningContextKey = "pool_math_reasoning_effort"
const DefaultPoolMathModel = "gpt-6.3-astra"
const DefaultPoolMathReasoningEffort = "low"

var poolMathModelName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,127}$`)

type PoolMathQuestion struct {
	Question       string `json:"question"`
	ExpectedAnswer string `json:"expected_answer"`
}

type PoolSettings struct {
	MathModel           string             `json:"math_model"`
	MathReasoningEffort string             `json:"math_reasoning_effort"`
	MathEnabled         bool               `json:"math_enabled"`
	PollMinutes         int                `json:"poll_minutes"`
	Questions           []PoolMathQuestion `json:"questions"`
	PoolMathQuestion
	AutoReloginEnabled bool `json:"auto_relogin_enabled"`
}

func (s *PoolSettings) Validate() error {
	s.MathModel = strings.TrimSpace(s.MathModel)
	if s.MathModel == "" {
		s.MathModel = DefaultPoolMathModel
	}
	if !poolMathModelName.MatchString(s.MathModel) || isOpenAIImageModel(s.MathModel) {
		return errors.New("请输入有效的文本模型名称，最多 128 个字符")
	}
	s.MathReasoningEffort = strings.TrimSpace(s.MathReasoningEffort)
	if s.MathReasoningEffort == "" {
		s.MathReasoningEffort = DefaultPoolMathReasoningEffort
	}
	switch s.MathReasoningEffort {
	case "minimal", "low", "medium", "high", "xhigh", "max":
	default:
		return errors.New("推理强度无效")
	}

	if s.PollMinutes < 1 || s.PollMinutes > 1440 {
		return errors.New("轮询间隔必须为 1 到 1440 分钟")
	}
	if s.Questions == nil && s.Question != "" {
		s.Questions = []PoolMathQuestion{s.PoolMathQuestion}
	}
	if len(s.Questions) < 1 || len(s.Questions) > 32 {
		return errors.New("请配置 1 到 32 道题目")
	}
	for i := range s.Questions {
		q := &s.Questions[i]
		q.Question = strings.TrimSpace(q.Question)
		q.ExpectedAnswer = strings.TrimSpace(q.ExpectedAnswer)
		if q.Question == "" || q.ExpectedAnswer == "" || utf8.RuneCountInString(q.Question) > 2000 || utf8.RuneCountInString(q.ExpectedAnswer) > 256 || strings.ContainsRune(q.Question+q.ExpectedAnswer, 0) {
			return errors.New("题目和答案不能为空，题目最多 2000 字，答案最多 256 字")
		}
	}
	s.PoolMathQuestion = s.Questions[0]
	return nil
}

type PoolMathJob struct {
	RequestedModel  string
	ReasoningEffort string
	Reason          string
	HTTPStatus      int
	Model           string
	AccountID       int64
	Lease           int64
	PoolMathQuestion
}
type PoolMathSample struct {
	Status    string    `json:"status"`
	CheckedAt time.Time `json:"checked_at"`
}

type PoolMathResult struct {
	PoolMathSample
	PoolMathQuestion
	ActualAnswer    string `json:"actual_answer"`
	Reason          string `json:"reason,omitempty"`
	HTTPStatus      int    `json:"http_status,omitempty"`
	Model           string `json:"model,omitempty"`
	ReasoningEffort string `json:"reasoning_effort,omitempty"`
}
type PoolMathStore interface {
	Settings(context.Context) (PoolSettings, error)
	UpdateSettings(context.Context, PoolSettings) error
	ClaimMath(context.Context) (*PoolMathJob, error)
	FinishMath(context.Context, *PoolMathJob, string, string) ([]int64, error)
	History(context.Context, []int64, bool) (map[int64][]PoolMathResult, error)
}

type PoolMathService struct {
	Store     PoolMathStore
	probe     func(context.Context, *PoolMathJob) (string, string)
	eligible  func(context.Context, *Account, string) bool
	accounts  AccountRepository
	snapshots *SchedulerSnapshotService
	ctx       context.Context
	cancel    context.CancelFunc
	start     sync.Once
	wg        sync.WaitGroup
}

func ProvidePoolMathService(store PoolMathStore, tester *AccountTestService, accounts AccountRepository, snapshots *SchedulerSnapshotService) *PoolMathService {
	ctx, cancel := context.WithCancel(context.Background())
	return &PoolMathService{Store: store, probe: tester.probePoolMath, eligible: tester.poolMathProbeEligible, accounts: accounts, snapshots: snapshots, ctx: ctx, cancel: cancel}
}

func (s *PoolMathService) Start() {
	s.start.Do(func() {
		// Independent database leases let replicas share work. Keep concurrency bounded.
		for range 2 {
			s.wg.Go(func() { s.run(s.ctx) })
		}
	})
}

func (s *PoolMathService) Stop() { s.cancel(); s.wg.Wait() }

func (s *PoolMathService) run(ctx context.Context) {
	for ctx.Err() == nil {
		worked, err := s.tick(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			slog.Warn("pool_math_worker_failed", "error", err)
		}
		if worked && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func (s *PoolMathService) tick(ctx context.Context) (bool, error) {
	job, err := s.Store.ClaimMath(ctx)
	if err != nil || job == nil {
		return false, err
	}
	probeCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	status, answer := s.probe(probeCtx, job)
	cancel()
	if ctx.Err() != nil {
		return true, ctx.Err()
	}
	// Native account state can change while the upstream request is in flight.
	if s.accounts != nil && s.eligible != nil {
		latest, lookupErr := s.accounts.GetByID(ctx, job.AccountID)
		if lookupErr != nil {
			return true, lookupErr
		}
		if !s.eligible(ctx, latest, job.RequestedModel) {
			status, answer = "skipped", ""
		}
	}
	ids, err := s.Store.FinishMath(ctx, job, status, answer)
	if err != nil || len(ids) == 0 || s.snapshots == nil {
		return true, err
	}
	accounts, err := s.accounts.GetByIDs(ctx, ids)
	if err != nil {
		return true, err
	}
	for _, a := range accounts {
		if err = s.snapshots.UpdateAccountInCache(ctx, a); err != nil {
			return true, err
		}
	}
	return true, nil
}

func (s *AccountTestService) probePoolMath(ctx context.Context, job *PoolMathJob) (string, string) {
	if job.RequestedModel == "" {
		job.RequestedModel = DefaultPoolMathModel
	}
	if job.ReasoningEffort == "" {
		job.ReasoningEffort = DefaultPoolMathReasoningEffort
	}
	ctx = context.WithValue(ctx, schedulingControlProbeKey{}, true)
	writer := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(writer)
	c.Request = httptest.NewRequestWithContext(ctx, "POST", "/pool-math", nil)
	c.Set(accountTestBackgroundKey, true)
	c.Set(poolMathProbeContextKey, true)
	c.Set(poolMathReasoningContextKey, job.ReasoningEffort)
	initAccountTestLogger(c, job.AccountID, job.RequestedModel, AccountTestModeDefault)
	account, err := s.accountRepo.GetByID(c.Request.Context(), job.AccountID)
	if err != nil || account == nil {
		job.Reason = "account_unavailable"
		return "inconclusive", ""
	}
	if !s.poolMathProbeEligible(ctx, account, job.RequestedModel) {
		return "skipped", ""
	}

	job.Model = normalizeOpenAIModelForUpstream(account, account.GetMappedModel(job.RequestedModel))
	if isOpenAIImageModel(job.Model) {
		job.Reason = "unsupported_model"
		return "inconclusive", ""
	}
	bindAccountTestPlatform(c, account)
	prompt := job.Question + "\n只输出最终答案，不要解释，不要使用 Markdown。"
	err = s.testOpenAIAccountConnection(c, account, job.RequestedModel, prompt, AccountTestModeDefault)
	job.HTTPStatus = c.GetInt(poolMathHTTPStatusKey)
	if err != nil || ctx.Err() != nil {
		job.Reason = c.GetString(poolMathProbeReasonKey)
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			job.Reason = "timeout"
		} else if job.Reason == "" {
			job.Reason = "request_failed"
		}
		return "inconclusive", ""
	}
	status, answer := scorePoolMath(writer.Body.String(), job.ExpectedAnswer, account)
	if status == "inconclusive" {
		// A completed response rejected by scoring has invalid or sensitive output.
		job.Reason = "invalid_response"
	}
	return status, answer
}

// A probe is admitted only when the native request scheduler accepts the
// account and model. No error-code list or health-result override grants access.
func (s *AccountTestService) poolMathProbeEligible(ctx context.Context, account *Account, model string) bool {
	return s.backgroundProbeEligible(ctx, account, model, account.poolMathDegraded())
}

func (s *AccountTestService) backgroundProbeEligible(ctx context.Context, account *Account, model string, recovery bool) bool {
	if account == nil || account.Platform != PlatformOpenAI || account.Type != AccountTypeOAuth ||
		account.ParentAccountID != nil || account.IsSyntheticUITest() {
		return false
	}
	gateway := s.openaiGatewayService
	if gateway == nil {
		return false
	}
	if recovery && !account.Schedulable && gateway.schedulingControl != nil && gateway.schedulingControl.store != nil {
		var err error
		account, err = gateway.schedulingControl.store.RecoveryAccount(ctx, account)
		if err != nil || account == nil {
			return false
		}
	}
	ctx = gateway.withOpenAIQuotaAutoPauseContext(ctx)
	if !isOpenAICompatibleAccountEligibleForRequest(ctx, account, PlatformOpenAI, model, false, OpenAIEndpointCapabilityResponses) {
		return false
	}
	if gateway.isOpenAIAccountBlockedBySchedulingThreshold(ctx, account) {
		return false
	}
	scheduler := &defaultOpenAIAccountScheduler{service: gateway}
	request := OpenAIAccountScheduleRequest{Platform: PlatformOpenAI, RequestedModel: model, RequiredCapability: OpenAIEndpointCapabilityResponses}
	// An account shared by several groups may be probed only if the scheduler
	// accepts it in at least one group. Health recovery ignores only the controller's
	// own exclusion, after native account/model/runtime checks have passed.
	groups := account.GroupIDs
	if len(groups) == 0 {
		groups = []int64{0}
	}
	for _, id := range groups {
		request.GroupID = nil
		if id != 0 {
			groupID := id
			request.GroupID = &groupID
		}
		request.RequirePrivacySet = gateway.openAIGroupRequiresPrivacySet(ctx, request.GroupID)
		if _, managed := gateway.schedulingControl.GroupPatch(request.GroupID, account.ID); recovery && managed {
			if compatible, _ := scheduler.isAccountNativeRequestCompatibleReason(ctx, account, request); compatible {
				return true
			}
		} else if scheduler.isAccountRequestCompatible(ctx, account, request) {
			return true
		}
	}
	return false
}

// Keep only bounded diagnostic categories. Never retain upstream error text,
// response bodies, URLs or authentication material in math history.
func poolMathTransportReason(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, ErrInferenceExitUnavailable):
		return "proxy_unavailable"
	default:
		return "request_failed"
	}
}

func poolMathFailureReason(c *gin.Context, message string) string {
	if reason := c.GetString(poolMathProbeReasonKey); reason != "" {
		return reason
	}
	if status := c.GetInt(poolMathHTTPStatusKey); status != 0 && status != http.StatusOK {
		return "upstream_http_error"
	}
	switch message {
	case "No access token available", "Failed to build Agent Identity authentication":
		return "credentials_unavailable"
	case "Responses test finished without text output":
		return "empty_response"
	case "Stream ended before response.completed", "Responses test ended without a successful completion":
		return "incomplete_response"
	default:
		return "request_failed"
	}
}

func scorePoolMath(body, expected string, account *Account) (string, string) {
	if !schedulingControlProbeSucceeded(body) {
		return "inconclusive", ""
	}
	answer, _ := parseTestSSEOutput(body)
	answer = strings.TrimSpace(answer)
	if answer == "" || strings.ContainsRune(answer, 0) {
		return "inconclusive", ""
	}
	// A provider error may be delivered as successful output. Never store echoed
	// authorization material as the actual answer.
	for _, key := range []string{"access_token", "refresh_token", "id_token", "api_key", "agent_private_key", "session_key", "cookie"} {
		if value := account.GetCredential(key); value != "" && strings.Contains(answer, value) {
			return "inconclusive", ""
		}
	}
	if strings.Contains(answer, "AgentAssertion ") || account.Proxy != nil && account.Proxy.Password != "" && strings.Contains(answer, account.Proxy.Password) {
		return "inconclusive", ""
	}
	if answer == strings.TrimSpace(expected) {
		return "normal", answer
	}
	// Bound history independently of upstream verbosity.
	runes := []rune(answer)
	if len(runes) > 2048 {
		answer = string(runes[:2047]) + "…"
	}
	return "degraded", answer
}

// Classify known upstream errors without retaining arbitrary provider text.
func poolMathHTTPReason(body []byte) string {
	var payload struct {
		Error  json.RawMessage `json:"error"`
		Detail json.RawMessage `json:"detail"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return "upstream_http_error"
	}
	var text string
	var fields struct {
		Code    string `json:"code"`
		Type    string `json:"type"`
		Param   string `json:"param"`
		Message string `json:"message"`
	}
	if json.Unmarshal(payload.Error, &fields) == nil {
		text = fields.Code + " " + fields.Type + " " + fields.Param + " " + fields.Message
	} else {
		_ = json.Unmarshal(payload.Error, &text)
	}
	var detail string
	_ = json.Unmarshal(payload.Detail, &detail)
	text = strings.ToLower(text + " " + detail)
	switch {
	case strings.Contains(text, "model") && (strings.Contains(text, "not supported") || strings.Contains(text, "unsupported") || strings.Contains(text, "not found") || strings.Contains(text, "not exist") || strings.Contains(text, "not available")):
		return "model_unavailable"
	case strings.Contains(text, "unsupported_country") || strings.Contains(text, "unsupported country"):
		return "region_unavailable"
	case (strings.Contains(text, "zstd") || strings.Contains(text, "encoding") || strings.Contains(text, "compression")) && (strings.Contains(text, "invalid") || strings.Contains(text, "unsupported") || strings.Contains(text, "decompress")):
		return "encoding_rejected"
	case strings.Contains(text, "instructions") && (strings.Contains(text, "required") || strings.Contains(text, "must")):
		return "instructions_rejected"
	case strings.Contains(text, "store") && strings.Contains(text, "false"):
		return "storage_rejected"
	case strings.Contains(text, "invalid_json") || strings.Contains(text, "invalid json") || strings.Contains(text, "parse") && strings.Contains(text, "body"):
		return "payload_rejected"
	case strings.Contains(text, "unsupported_parameter") || strings.Contains(text, "unsupported parameter"):
		return "parameter_rejected"
	default:
		return "upstream_http_error"
	}
}
