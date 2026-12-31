package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/oauthimport"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"go.uber.org/zap"
)

// AutoReloginConfig deliberately never exposes passwords, mailbox URLs or ciphertext.
type AutoReloginConfig struct {
	RetryCount         int                    `json:"retry_count"`
	NextRetryAt        *time.Time             `json:"next_retry_at,omitempty"`
	AttemptFingerprint string                 `json:"-"`
	Stage              string                 `json:"stage,omitempty"`
	Progress           []oauthimport.Progress `json:"progress,omitempty"`
	HTTPStatus         int                    `json:"http_status,omitempty"`
	RestoreSchedulable bool                   `json:"-"`
	ProxyFingerprint   string                 `json:"-"`
	AccountID          int64                  `json:"account_id"`
	Enabled            bool                   `json:"enabled"`
	HasCredentials     bool                   `json:"has_credentials"`
	State              string                 `json:"state"`
	Reason             string                 `json:"reason,omitempty"`
	LastAttempt        *time.Time             `json:"last_attempt,omitempty"`
	LastSuccess        *time.Time             `json:"last_success,omitempty"`
	ProxyID            int64                  `json:"proxy_id,omitempty"`
	Revision           int64                  `json:"-"`
	Encrypted          string                 `json:"-"`
	SourceError        string                 `json:"-"`
	CommittedVersion   int64                  `json:"-"`
}

type AutoReloginStore interface {
	Get(context.Context, int64) (AutoReloginConfig, error)
	Save(context.Context, *Account, bool, string) (AutoReloginConfig, error)
	Candidates(context.Context, int64, bool) ([]int64, error)
	BindProxy(context.Context, AutoReloginConfig, *Proxy) (AutoReloginConfig, bool, error)
	ProxyValid(context.Context, AutoReloginConfig) (bool, error)
	Progress(context.Context, AutoReloginConfig, string) error
	Claim(context.Context, AutoReloginConfig, *Account) (AutoReloginConfig, bool, error)
	Valid(context.Context, AutoReloginConfig, *Account) (bool, error)
	Finish(context.Context, AutoReloginConfig, string, int) error
	Stage(context.Context, AutoReloginConfig, *Account, map[string]any) (bool, error)
	Activate(context.Context, AutoReloginConfig, *Account) (bool, error)
}

var ErrAutoReloginWorkspace = errors.New("未能确认账号的原工作区，请先手动重新授权后再开启自动重登")

var ErrAutoReloginConfig = errors.New("自动重新登录配置无效，请检查账号、固定代理和登录资料")

// Only permanent authentication failures qualify. Network, quota, proxy and
// provider/client configuration errors never trigger password-based login.
func NeedsAutoRelogin(a *Account) bool {
	if a == nil || a.Platform != PlatformOpenAI || a.Type != AccountTypeOAuth || a.IsOpenAIPersonalAccessToken() || a.IsOpenAIAgentIdentity() || a.IsShadow() || a.Status != StatusError {
		return false
	}
	msg := strings.ToLower(a.ErrorMessage)
	if strings.HasPrefix(msg, "token refresh failed (non-retryable):") {
		for _, code := range []string{"invalid_grant", "invalid_refresh_token", "token_expired", "app_session_terminated", "refresh_token_reused", "refresh_token_invalidated", "no refresh token available"} {
			if strings.Contains(msg, code) {
				return true
			}
		}
	}
	for _, prefix := range []string{"token revoked (401):", "unauthorized (401):", "authentication failed (401): refresh_token missing", "oauth 401 (no refresh_token):", "openai access_token expired and refresh_token is missing"} {
		if strings.HasPrefix(msg, prefix) {
			return true
		}
	}
	return false
}

type AutoReloginService struct {
	store     AutoReloginStore
	accounts  AccountRepository
	proxies   ProxyRepository
	oauth     *OpenAIOAuthService
	secrets   SecretEncryptor
	cache     GeminiTokenCache
	scheduler SchedulerCache
	temp      TempUnschedCache
	blocker   AccountRuntimeBlocker
	authorize func(context.Context, oauthimport.BrowserInput) oauthimport.BrowserResult
	available func() bool
	wait      func(context.Context, time.Duration) error
	mu        sync.Mutex
	running   map[int64]context.CancelFunc
	cancel    context.CancelFunc
	done      chan struct{}
}

func NewAutoReloginService(store AutoReloginStore, accounts AccountRepository, proxies ProxyRepository, oauth *OpenAIOAuthService, secrets SecretEncryptor, cache GeminiTokenCache, scheduler SchedulerCache, temp TempUnschedCache, blocker AccountRuntimeBlocker) *AutoReloginService {
	return &AutoReloginService{store: store, accounts: accounts, proxies: proxies, oauth: oauth, secrets: secrets, cache: cache, scheduler: scheduler, temp: temp, blocker: blocker, authorize: oauthimport.Authorize, available: oauthimport.Available, wait: waitAutoRelogin, running: map[int64]context.CancelFunc{}}
}
func (s *AutoReloginService) Get(ctx context.Context, id int64) (AutoReloginConfig, error) {
	return s.store.Get(ctx, id)
}
func (s *AutoReloginService) Configure(ctx context.Context, id int64, enabled bool, entry *oauthimport.Entry) (AutoReloginConfig, error) {
	a, err := s.accounts.GetByID(ctx, id)
	if err != nil || a == nil || a.Platform != PlatformOpenAI || a.Type != AccountTypeOAuth || a.IsOpenAIPersonalAccessToken() || a.IsShadow() {
		return AutoReloginConfig{}, ErrAutoReloginConfig
	}
	encrypted := ""
	if enabled {
		if OAuthAccountWorkspaceID(a) == "" {
			return AutoReloginConfig{}, ErrAutoReloginWorkspace
		}
		if a.IsOpenAIAgentIdentity() || !s.available() || a.ProxyID == nil {
			return AutoReloginConfig{}, ErrAutoReloginConfig
		}
		p, err := s.proxies.GetByID(ctx, *a.ProxyID)
		if err != nil || p == nil || p.Status != "active" || (p.Protocol != "http" && p.Protocol != "https") {
			return AutoReloginConfig{}, ErrAutoReloginConfig
		}
		if entry != nil {
			if !strings.EqualFold(entry.Email, a.GetCredential("email")) {
				return AutoReloginConfig{}, ErrAutoReloginConfig
			}
			raw, err := json.Marshal(entry)
			if err != nil {
				return AutoReloginConfig{}, ErrAutoReloginConfig
			}
			encrypted, err = s.secrets.Encrypt(string(raw))
			clear(raw)
			if err != nil {
				return AutoReloginConfig{}, ErrAutoReloginConfig
			}
		} else {
			previous, err := s.store.Get(ctx, id)
			if err != nil || previous.Encrypted == "" {
				return AutoReloginConfig{}, ErrAutoReloginConfig
			}
			var saved oauthimport.Entry
			raw, err := s.secrets.Decrypt(previous.Encrypted)
			if err != nil || json.Unmarshal([]byte(raw), &saved) != nil || !strings.EqualFold(saved.Email, a.GetCredential("email")) {
				return AutoReloginConfig{}, ErrAutoReloginConfig
			}
			encrypted = previous.Encrypted
		}
	}
	result, err := s.store.Save(ctx, a, enabled, encrypted)
	if err == nil {
		s.mu.Lock()
		if cancel := s.running[id]; cancel != nil {
			cancel()
		}
		s.mu.Unlock()
	}
	return result, err
}
func (s *AutoReloginService) Start() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.done != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		retryTicker := time.NewTicker(2 * time.Second)
		defer retryTicker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.Tick(ctx)
			case <-retryTicker.C:
				s.tick(ctx, true)
			}
		}
	}()
}
func (s *AutoReloginService) Stop() {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	s.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}
func (s *AutoReloginService) Tick(ctx context.Context) { s.tick(ctx, false) }
func (s *AutoReloginService) tick(ctx context.Context, retriesOnly bool) {
	var after int64
	for ctx.Err() == nil {
		ids, err := s.store.Candidates(ctx, after, retriesOnly)
		if err != nil {
			logger.FromContext(ctx).Warn("oauth_relogin.candidates_failed")
			return
		}
		if len(ids) == 0 {
			return
		}
		for _, id := range ids {
			if ctx.Err() != nil {
				return
			}
			s.process(ctx, id)
			after = id
		}
	}
}

func (s *AutoReloginService) process(parent context.Context, id int64) {
	cfg, err := s.store.Get(parent, id)
	if err != nil || !cfg.Enabled {
		return
	}
	a, err := s.accounts.GetByID(parent, id)
	if err != nil || a == nil {
		return
	}
	if cfg.State == "syncing" {
		s.sync(parent, cfg, a)
		return
	}
	if !NeedsAutoRelogin(a) || !s.available() {
		return
	}
	claim, ok, err := s.store.Claim(parent, cfg, a)
	if err != nil || !ok {
		return
	}
	ctx, cancel := context.WithTimeout(parent, 8*time.Minute)
	defer cancel()
	s.mu.Lock()
	s.running[id] = cancel
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.running, id); s.mu.Unlock() }()
	httpStatus := 0
	finish := func(reason string) {
		c, stop := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
		defer stop()
		if err := s.store.Finish(c, claim, reason, httpStatus); err != nil {
			logger.FromContext(c).Warn("oauth_relogin.finish_failed", zap.Int64("account_id", id))
		}
		if final, err := s.store.Get(c, id); err == nil {
			logger.FromContext(c).Info("oauth_relogin.finished", zap.Int64("account_id", id), zap.String("reason", reason), zap.Int("http_status", httpStatus), zap.String("state", final.State), zap.Int("retry_count", final.RetryCount), zap.Any("next_retry_at", final.NextRetryAt))
		}
	}
	if OAuthAccountWorkspaceID(a) == "" {
		finish("workspace_unconfirmed")
		return
	}
	if a.ProxyID == nil || *a.ProxyID != claim.ProxyID {
		finish("proxy_changed")
		return
	}
	var entry oauthimport.Entry
	secret, err := s.secrets.Decrypt(claim.Encrypted)
	if err != nil || json.Unmarshal([]byte(secret), &entry) != nil || !strings.EqualFold(entry.Email, a.GetCredential("email")) {
		finish("credentials_missing")
		return
	}
	secret = ""
	proxy, err := s.proxies.GetByID(ctx, claim.ProxyID)
	if err != nil || proxy == nil || proxy.Status != "active" || (proxy.Protocol != "http" && proxy.Protocol != "https") {
		finish("proxy_unavailable")
		return
	}
	claim, ok, err = s.store.BindProxy(ctx, claim, proxy)
	if err != nil || !ok {
		finish("proxy_changed")
		return
	}
	proxyURL := proxy.URL()
	auth, err := s.oauth.GenerateAuthURL(ctx, &claim.ProxyID, "", PlatformOpenAI)
	if err != nil {
		finish("authorization_failed")
		return
	}
	defer s.oauth.DiscardImportSession(auth.SessionID)
	savedProxy, ok := s.oauth.ImportSessionProxyURL(auth.SessionID)
	if !ok || savedProxy != proxyURL {
		finish("proxy_changed")
		return
	}
	// Stop on opt-out, manual reauthorization, proxy reassignment or database loss.
	watchCtx, stopWatching := context.WithCancel(ctx)
	defer stopWatching()
	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
				valid, err := s.store.Valid(ctx, claim, a)
				p, pErr := s.proxies.GetByID(ctx, claim.ProxyID)
				if err != nil || !valid || pErr != nil || p == nil || p.Status != "active" || p.URL() != proxyURL {
					cancel()
					return
				}
			}
		}
	}()
	// Spread starts without holding a browser process. The existing watcher and
	// a final validity check fence opt-out, manual grants and proxy edits.
	if err := s.store.Progress(ctx, claim, "authorizing"); err != nil {
		finish("configuration_changed")
		return
	}
	delay := time.Duration(0)
	if claim.RetryCount == 0 {
		delay = autoReloginStartDelay()
	}
	if err := s.wait(ctx, delay); err != nil {
		reason := "configuration_changed"
		if parent.Err() != nil {
			reason = "interrupted"
		} else if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			reason = "timeout"
		}
		finish(reason)
		return
	}
	ready, validErr := s.store.Valid(ctx, claim, a)
	boundProxy, proxyErr := s.proxies.GetByID(ctx, claim.ProxyID)
	if validErr != nil || !ready || proxyErr != nil || boundProxy == nil || boundProxy.Status != "active" || boundProxy.URL() != proxyURL {
		finish("configuration_changed")
		return
	}
	result := s.authorize(ctx, oauthimport.BrowserInput{Entry: entry, AuthURL: auth.AuthURL, ProxyURL: proxyURL, WorkspaceID: OAuthAccountWorkspaceID(a), OnProgress: func(stage string) {
		if !oauthimport.ValidProgressStage(stage) {
			return
		}
		if err := s.store.Progress(ctx, claim, stage); err != nil {
			cancel()
			return
		}
		logger.FromContext(ctx).Info("oauth_relogin.progress", zap.Int64("account_id", id), zap.String("stage", stage))
	}})
	entry = oauthimport.Entry{}
	stopWatching()
	<-watchDone
	if ctx.Err() != nil {
		reason := "configuration_changed"
		if parent.Err() != nil {
			reason = "interrupted"
		} else if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			reason = "timeout"
		}
		finish(reason)
		return
	}
	if result.Status != "authorized" {
		httpStatus = result.HTTPStatus
		if httpStatus < 100 || httpStatus > 599 {
			httpStatus = 0
		}
		finish(result.FailureReason())
		return
	}
	work, stop := context.WithTimeout(ctx, 45*time.Second)
	defer stop()
	valid, err := s.store.Valid(work, claim, a)
	p, pErr := s.proxies.GetByID(work, claim.ProxyID)
	if err != nil || !valid || pErr != nil || p == nil || p.Status != "active" || p.URL() != proxyURL {
		finish("configuration_changed")
		return
	}
	token, err := s.oauth.ExchangeCode(work, &OpenAIExchangeCodeInput{SessionID: auth.SessionID, Code: result.Code, State: result.State})
	if err != nil {
		finish("token_exchange_failed")
		return
	}
	if token.Email == "" || !strings.EqualFold(token.Email, a.GetCredential("email")) || token.AccessToken == "" || token.RefreshToken == "" || (token.ChatGPTAccountID != OAuthAccountWorkspaceID(a)) || (result.WorkspaceID != "" && token.ChatGPTAccountID != result.WorkspaceID) {
		finish("account_mismatch")
		return
	}
	credentials := make(map[string]any, len(a.Credentials)+5)
	for k, v := range a.Credentials {
		credentials[k] = v
	}
	for k, v := range s.oauth.BuildAccountCredentials(token) {
		credentials[k] = v
	}
	version := time.Now().UnixMilli()
	if version <= a.GetCredentialAsInt64("_token_version") {
		version = a.GetCredentialAsInt64("_token_version") + 1
	}
	credentials["_token_version"] = version
	p, pErr = s.proxies.GetByID(work, claim.ProxyID)
	if pErr != nil || p == nil || p.Status != "active" || p.URL() != proxyURL {
		finish("proxy_changed")
		return
	}
	staged, err := s.store.Stage(work, claim, a, credentials)
	if err != nil || !staged {
		finish("configuration_changed")
		return
	}
	current, err := s.accounts.GetByID(work, id)
	if err != nil {
		return
	}
	cfg, err = s.store.Get(work, id)
	if err == nil {
		s.sync(work, cfg, current)
	}
}
func (s *AutoReloginService) sync(ctx context.Context, cfg AutoReloginConfig, a *Account) {
	if a == nil || cfg.State != "syncing" || !cfg.Enabled {
		return
	}
	if a.ProxyID == nil || *a.ProxyID != cfg.ProxyID || a.GetCredentialAsInt64("_token_version") != cfg.CommittedVersion || a.Status != StatusError || a.ErrorMessage != cfg.SourceError {
		_ = s.store.Finish(ctx, cfg, "configuration_changed", 0)
		return
	}
	validProxy, err := s.store.ProxyValid(ctx, cfg)
	if err != nil {
		return
	}
	if !validProxy {
		_ = s.store.Finish(ctx, cfg, "proxy_changed", 0)
		return
	}
	// Keep the account blocked until stale token state can be removed. A cache
	// outage retries this phase on the next tick without repeating browser login.
	if s.cache == nil || s.cache.DeleteAccessToken(ctx, OpenAITokenCacheKey(a)) != nil {
		return
	}
	if s.temp != nil && AutoReloginClearsTemp(a) && s.temp.DeleteTempUnsched(ctx, a.ID) != nil {
		return
	}
	ok, err := s.store.Activate(ctx, cfg, a)
	if err != nil || !ok {
		return
	}
	if s.blocker != nil {
		s.blocker.ClearAccountSchedulingBlock(a.ID)
	}
	if current, err := s.accounts.GetByID(ctx, a.ID); err == nil && s.scheduler != nil {
		_ = s.scheduler.SetAccount(ctx, current)
	}
}

func AutoReloginClearsTemp(a *Account) bool {
	reason := strings.ToLower(a.TempUnschedulableReason)
	return strings.HasPrefix(reason, "oauth 401") || strings.HasPrefix(reason, "authentication failed (401)")
}
