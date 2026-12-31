package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/oauthimport"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

type reloginAccounts struct {
	AccountRepository
	a *Account
}

func (r *reloginAccounts) GetByID(context.Context, int64) (*Account, error) {
	a := *r.a
	a.Credentials = map[string]any{}
	for k, v := range r.a.Credentials {
		a.Credentials[k] = v
	}
	return &a, nil
}

type reloginProxies struct {
	ProxyRepository
	p *Proxy
}

func (r *reloginProxies) GetByID(context.Context, int64) (*Proxy, error) { p := *r.p; return &p, nil }

type reloginCipher struct{}

func (reloginCipher) Encrypt(s string) (string, error) {
	return base64.StdEncoding.EncodeToString([]byte(s)), nil
}
func (reloginCipher) Decrypt(s string) (string, error) {
	b, e := base64.StdEncoding.DecodeString(s)
	return string(b), e
}

type reloginCache struct {
	GeminiTokenCache
	down bool
}

func (c *reloginCache) DeleteAccessToken(context.Context, string) error {
	if c.down {
		return errors.New("cache down")
	}
	return nil
}

type reloginTokens struct {
	OpenAIOAuthClient
	before    func()
	calls     int
	workspace string
}

func (c *reloginTokens) ExchangeCode(_ context.Context, code, verifier, redirect, proxy, client string) (*openai.TokenResponse, error) {
	c.calls++
	if c.before != nil {
		c.before()
	}
	claims, _ := json.Marshal(map[string]any{"email": "demo@example.com", "https://api.openai.com/auth": map[string]any{"chatgpt_account_id": c.workspace}})
	return &openai.TokenResponse{AccessToken: "new-access", RefreshToken: "new-refresh", IDToken: "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".synthetic", ExpiresIn: 3600}, nil
}

type reloginMemory struct {
	proxies *reloginProxies
	bound   string
	cfg     AutoReloginConfig
	repo    *reloginAccounts
}

func (m *reloginMemory) Get(context.Context, int64) (AutoReloginConfig, error) { return m.cfg, nil }
func (m *reloginMemory) Save(_ context.Context, a *Account, on bool, enc string) (AutoReloginConfig, error) {
	m.cfg = AutoReloginConfig{AccountID: a.ID, Enabled: on, Encrypted: enc, HasCredentials: enc != "", Revision: m.cfg.Revision + 1, State: "ready"}
	if !on {
		m.cfg.State = "disabled"
		m.cfg.Encrypted = ""
		m.cfg.HasCredentials = false
	} else {
		m.cfg.ProxyID = *a.ProxyID
	}
	return m.cfg, nil
}
func (m *reloginMemory) Candidates(_ context.Context, after int64, retriesOnly bool) ([]int64, error) {
	if retriesOnly && m.cfg.State != "retry_wait" {
		return nil, nil
	}
	if after < 1 && m.cfg.Enabled && m.repo.a.Status == StatusError && (m.cfg.State == "ready" || m.cfg.State == "succeeded" || m.cfg.State == "syncing" || (m.cfg.State == "retry_wait" && m.cfg.NextRetryAt != nil && !m.cfg.NextRetryAt.After(time.Now()))) {
		return []int64{1}, nil
	}
	return nil, nil
}
func (m *reloginMemory) Claim(_ context.Context, c AutoReloginConfig, a *Account) (AutoReloginConfig, bool, error) {
	if !m.cfg.Enabled || m.cfg.Revision != c.Revision || (m.cfg.State != "ready" && m.cfg.State != "succeeded" && m.cfg.State != "retry_wait") {
		return c, false, nil
	}
	if m.cfg.State == "retry_wait" {
		if m.cfg.NextRetryAt == nil || m.cfg.NextRetryAt.After(time.Now()) || m.cfg.RetryCount >= AutoReloginMaxRetries {
			return c, false, nil
		}
		m.cfg.RetryCount++
	} else if m.cfg.State == "succeeded" {
		m.cfg.RetryCount = 0
	}
	m.cfg.NextRetryAt = nil
	m.cfg.State = "running"
	m.cfg.Revision++
	m.cfg.SourceError = a.ErrorMessage
	return m.cfg, true, nil
}
func (m *reloginMemory) Valid(_ context.Context, c AutoReloginConfig, a *Account) (bool, error) {
	current := m.repo.a
	return m.cfg.Enabled && m.cfg.Revision == c.Revision && m.cfg.State == "running" && current.Status == StatusError && current.ErrorMessage == a.ErrorMessage && reflect.DeepEqual(current.Credentials, a.Credentials) && reflect.DeepEqual(current.ProxyID, a.ProxyID), nil
}
func (m *reloginMemory) Finish(_ context.Context, c AutoReloginConfig, reason string, http int) error {
	if m.cfg.Enabled && m.cfg.Revision == c.Revision {
		if delay := AutoReloginRetryDelay(reason, http, m.cfg.RetryCount); m.cfg.State == "running" && delay > 0 {
			next := time.Now().Add(delay)
			m.cfg.NextRetryAt = &next
			m.cfg.State = "retry_wait"
		} else {
			m.cfg.State = "blocked"
			m.cfg.NextRetryAt = nil
		}
		m.cfg.Reason = reason
		m.cfg.HTTPStatus = http
	}
	return nil
}
func (m *reloginMemory) Stage(ctx context.Context, c AutoReloginConfig, a *Account, cred map[string]any) (bool, error) {
	ok, _ := m.Valid(ctx, c, a)
	if !ok {
		return false, nil
	}
	m.repo.a.Credentials = cred
	m.cfg.State = "syncing"
	m.cfg.CommittedVersion = m.repo.a.GetCredentialAsInt64("_token_version")
	return true, nil
}
func (m *reloginMemory) Activate(_ context.Context, c AutoReloginConfig, a *Account) (bool, error) {
	if !m.cfg.Enabled || m.cfg.Revision != c.Revision || m.cfg.State != "syncing" {
		return false, nil
	}
	m.repo.a.Status = StatusActive
	m.repo.a.ErrorMessage = ""
	m.repo.a.Schedulable = true
	m.cfg.State = "succeeded"
	return true, nil
}
func reloginFixture(t *testing.T) (*AutoReloginService, *reloginMemory, *reloginTokens, *reloginCache, *reloginProxies) {
	t.Helper()
	id := int64(42)
	repo := &reloginAccounts{a: &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusError, ProxyID: &id, ErrorMessage: "Token refresh failed (non-retryable): invalid_grant", Credentials: map[string]any{"email": "demo@example.com", "access_token": "old-access", "refresh_token": "old-refresh", "chatgpt_account_id": "team-1", "_token_version": int64(1)}, Extra: map[string]any{"keep": "untouched"}, Concurrency: 12}}
	proxies := &reloginProxies{p: &Proxy{ID: id, Protocol: "http", Host: "proxy.example", Port: 8080, Status: "active"}}
	store := &reloginMemory{repo: repo, proxies: proxies, cfg: AutoReloginConfig{AccountID: 1, State: "disabled"}}
	tokens := &reloginTokens{workspace: "team-1"}
	cache := &reloginCache{}
	svc := NewAutoReloginService(store, repo, proxies, NewOpenAIOAuthService(proxies, tokens), reloginCipher{}, cache, nil, nil, nil)
	t.Cleanup(svc.oauth.Stop)
	svc.available = func() bool { return true }
	svc.wait = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	entry := oauthimport.Entry{Email: "demo@example.com", Password: "synthetic-password", TOTP: "JBSWY3DPEHPK3PXP", MailURL: "https://url.swyel.com/json/synthetic/demo@example.com"}
	if _, err := svc.Configure(t.Context(), 1, true, &entry); err != nil {
		t.Fatal(err)
	}
	svc.authorize = func(_ context.Context, input oauthimport.BrowserInput) oauthimport.BrowserResult {
		if input.Password != entry.Password || input.TOTP != entry.TOTP || input.MailURL != entry.MailURL || input.ProxyURL != proxies.p.URL() {
			t.Error("login data or fixed proxy lost")
		}
		u, _ := url.Parse(input.AuthURL)
		return oauthimport.BrowserResult{Status: "authorized", Code: "synthetic", State: u.Query().Get("state")}
	}
	return svc, store, tokens, cache, proxies
}
func TestAutoReloginRequiresConfirmedCredentialLoss(t *testing.T) {
	for _, msg := range []string{"rate limit", "proxy unavailable", "Token refresh failed (non-retryable): invalid_client", "upstream status 503", "Authentication failed (401): invalid or expired credentials"} {
		a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusError, ErrorMessage: msg}
		if NeedsAutoRelogin(a) {
			t.Fatalf("unexpected trigger %s", msg)
		}
	}
	for _, msg := range []string{"Token refresh failed (non-retryable): invalid_grant", "Token revoked (401): revoked", "openai access_token expired and refresh_token is missing"} {
		a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusError, ErrorMessage: msg}
		if !NeedsAutoRelogin(a) {
			t.Fatalf("missing trigger %s", msg)
		}
		a.Status = StatusActive
		if NeedsAutoRelogin(a) {
			t.Fatal("active account triggered")
		}
	}
}
func TestAutoReloginSuccessAndCacheRetryDoesNotRepeatLogin(t *testing.T) {
	s, store, tokens, cache, _ := reloginFixture(t)
	originalAuthorize := s.authorize
	s.authorize = func(ctx context.Context, input oauthimport.BrowserInput) oauthimport.BrowserResult {
		if input.WorkspaceID != OAuthAccountWorkspaceID(store.repo.a) {
			t.Fatal("automatic relogin did not retain the account workspace")
		}
		return originalAuthorize(ctx, input)
	}
	cache.down = true
	s.Tick(t.Context())
	if tokens.calls != 1 || store.cfg.State != "syncing" || store.repo.a.Status != StatusError {
		t.Fatal("account activated before cache cleanup")
	}
	cache.down = false
	s.Tick(t.Context())
	if tokens.calls != 1 || store.cfg.State != "succeeded" || store.repo.a.Status != StatusActive || store.repo.a.GetOpenAIRefreshToken() != "new-refresh" {
		t.Fatal("recovery or cache retry failed")
	}
	if store.repo.a.Concurrency != 12 || store.repo.a.Extra["keep"] != "untouched" || *store.repo.a.ProxyID != 42 {
		t.Fatal("unrelated settings changed")
	}
	public, _ := json.Marshal(store.cfg)
	if string(public) == "" || containsSecret(string(public)) {
		t.Fatal("public status leaked login data")
	}
}
func containsSecret(s string) bool {
	for _, v := range []string{"synthetic-password", "JBSWY3DPEHPK3PXP", "url.swyel.com", "encrypted_login"} {
		if strings.Contains(s, v) {
			return true
		}
	}
	return false
}
func TestAutoReloginStopsOnManualVerificationOrWrongCredentials(t *testing.T) {
	for _, reason := range []string{"manual_required", "login_rejected", "mail_timeout", "mail_unavailable"} {
		t.Run(reason, func(t *testing.T) {
			s, store, tokens, _, _ := reloginFixture(t)
			calls := 0
			s.authorize = func(context.Context, oauthimport.BrowserInput) oauthimport.BrowserResult {
				calls++
				return oauthimport.BrowserResult{Status: reason}
			}
			s.Tick(t.Context())
			s.Tick(t.Context())
			if calls != 1 || tokens.calls != 0 || store.cfg.State != "blocked" || store.cfg.Reason != reason {
				t.Fatal("failed login was retried")
			}
		})
	}
}
func TestAutoReloginOptOutErasesSecretsAndCancelsRunningAttempt(t *testing.T) {
	s, store, tokens, _, _ := reloginFixture(t)
	s.authorize = func(ctx context.Context, _ oauthimport.BrowserInput) oauthimport.BrowserResult {
		if _, err := s.Configure(ctx, 1, false, nil); err != nil {
			t.Fatal(err)
		}
		if ctx.Err() == nil {
			t.Error("opt-out did not cancel attempt")
		}
		return oauthimport.BrowserResult{Status: "authorized", Code: "synthetic", State: "unused"}
	}
	s.Tick(t.Context())
	if store.cfg.Enabled || store.cfg.Encrypted != "" || store.cfg.State != "disabled" || tokens.calls != 0 {
		t.Fatal("opt-out did not stop and erase")
	}
}
func TestAutoReloginDoesNotOverwriteManualReauthorization(t *testing.T) {
	s, store, tokens, _, _ := reloginFixture(t)
	tokens.before = func() {
		store.repo.a.Credentials = map[string]any{"email": "demo@example.com", "refresh_token": "manual-refresh", "_token_version": int64(99)}
	}
	s.Tick(t.Context())
	if store.repo.a.GetOpenAIRefreshToken() != "manual-refresh" || store.cfg.State != "blocked" {
		t.Fatal("manual authorization overwritten")
	}
}
func TestAutoReloginPreservesWorkspace(t *testing.T) {
	s, store, tokens, _, _ := reloginFixture(t)
	tokens.workspace = "other-team"
	s.Tick(t.Context())
	if store.cfg.State != "blocked" || store.cfg.Reason != "account_mismatch" || store.repo.a.GetOpenAIRefreshToken() != "old-refresh" {
		t.Fatal("workspace changed")
	}
}
func TestAutoReloginNeverFallsBackToDifferentProxy(t *testing.T) {
	s, store, tokens, _, proxies := reloginFixture(t)
	original := s.authorize
	s.authorize = func(ctx context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
		result := original(ctx, in)
		proxies.p.Port = 8081
		return result
	}
	s.Tick(t.Context())
	if tokens.calls != 0 || store.cfg.State != "blocked" {
		t.Fatal("proxy changed during login")
	}
}

func TestAutoReloginFencedBrowserResultCanResumeWithExistingCredentials(t *testing.T) {
	s, store, tokens, _, _ := reloginFixture(t)
	original := s.authorize
	s.authorize = func(ctx context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
		// Same committed state as UpdateSettings when an operator disables the global switch.
		store.cfg.Revision++
		store.cfg.State = "ready"
		return original(ctx, in)
	}
	s.Tick(t.Context())
	if tokens.calls != 0 || store.repo.a.Status != StatusError || store.cfg.State != "ready" || !store.cfg.HasCredentials {
		t.Fatal("global opt-out allowed an old browser result or erased recovery data")
	}
	s.authorize = original
	s.Tick(t.Context())
	if tokens.calls != 1 || store.repo.a.Status != StatusActive || store.cfg.State != "succeeded" {
		t.Fatal("re-enabled recovery did not resume")
	}
}

func (m *reloginMemory) BindProxy(_ context.Context, c AutoReloginConfig, p *Proxy) (AutoReloginConfig, bool, error) {
	m.bound = p.URL()
	return c, true, nil
}
func (m *reloginMemory) ProxyValid(context.Context, AutoReloginConfig) (bool, error) {
	return m.proxies.p.Status == "active" && m.proxies.p.URL() == m.bound, nil
}
func (m *reloginMemory) Progress(_ context.Context, _ AutoReloginConfig, stage string) error {
	m.cfg.Stage = stage
	return nil
}

func TestAuditReloginRejectsMissingWorkspaceBinding(t *testing.T) {
	s, store, tokens, _, _ := reloginFixture(t)
	delete(store.repo.a.Credentials, "chatgpt_account_id")
	tokens.workspace = "unexpected-personal"
	called := false
	s.authorize = func(_ context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
		called = true
		u, _ := url.Parse(in.AuthURL)
		return oauthimport.BrowserResult{Status: "authorized", Code: "synthetic", State: u.Query().Get("state"), WorkspaceID: "unexpected-personal"}
	}
	s.Tick(t.Context())
	if called || store.repo.a.Status == StatusActive {
		t.Fatalf("missing original workspace allowed browser=%v state=%s workspace=%s", called, store.cfg.State, OAuthAccountWorkspaceID(store.repo.a))
	}
}

func TestAuditReloginSyncRevalidatesProxy(t *testing.T) {
	for _, change := range []string{"disabled", "endpoint_changed"} {
		t.Run(change, func(t *testing.T) {
			s, store, tokens, cache, proxies := reloginFixture(t)
			cache.down = true
			s.Tick(t.Context())
			if store.cfg.State != "syncing" {
				t.Fatal("setup failed")
			}
			if change == "disabled" {
				proxies.p.Status = "disabled"
			} else {
				proxies.p.Port++
			}
			cache.down = false
			s.Tick(t.Context())
			if store.repo.a.Status == StatusActive {
				t.Fatalf("activated after proxy %s during cache outage, token exchanges=%d", change, tokens.calls)
			}
		})
	}
}

func TestAuditReloginRetainsBrowserDiagnostics(t *testing.T) {
	s, store, _, _, _ := reloginFixture(t)
	progressConnected := false
	s.authorize = func(_ context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
		progressConnected = in.OnProgress != nil
		return oauthimport.BrowserResult{Status: "browser_failed", Reason: "auth_http_error", HTTPStatus: 403}
	}
	s.Tick(t.Context())
	if store.cfg.Reason != "auth_http_error" {
		t.Errorf("specific diagnostic lost, stored reason=%s", store.cfg.Reason)
	}
	if !progressConnected {
		t.Error("browser progress callback is absent")
	}
}

func TestAuditReloginShutdownState(t *testing.T) {
	s, store, tokens, _, _ := reloginFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.authorize = func(context.Context, oauthimport.BrowserInput) oauthimport.BrowserResult {
		cancel()
		return oauthimport.BrowserResult{Status: "timeout"}
	}
	s.Tick(ctx)
	s.Tick(t.Context())
	if store.cfg.State != "blocked" || store.cfg.Reason != "interrupted" || tokens.calls != 0 {
		t.Fatal("unexpected cancellation behavior")
	}
	t.Log("shutdown blocks the attempt as interrupted and does not retry")
}

func TestAutoReloginWithThreeFieldCredentials(t *testing.T) {
	svc, store, tokens, _, proxies := reloginFixture(t)
	rows, err := oauthimport.Parse("demo@example.com----synthetic-password----JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Configure(t.Context(), 1, true, &rows[0]); err != nil {
		t.Fatal(err)
	}
	calls := 0
	svc.authorize = func(_ context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
		calls++
		if in.MailURL != "" || in.TOTP != rows[0].TOTP || in.Password != rows[0].Password || in.ProxyURL != proxies.p.URL() {
			t.Fatal("three-field credentials changed")
		}
		u, _ := url.Parse(in.AuthURL)
		return oauthimport.BrowserResult{Status: "authorized", Code: "synthetic", State: u.Query().Get("state")}
	}
	svc.Tick(t.Context())
	if calls != 1 || tokens.calls != 1 || store.cfg.State != "succeeded" {
		t.Fatal("three-field automatic relogin failed")
	}
}

func TestAutoReloginMissingMailboxStopsUntilCredentialsReplaced(t *testing.T) {
	svc, store, tokens, _, _ := reloginFixture(t)
	original := svc.authorize
	rows, err := oauthimport.Parse("demo@example.com----synthetic-password----JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = svc.Configure(t.Context(), 1, true, &rows[0]); err != nil {
		t.Fatal(err)
	}
	encrypted := store.cfg.Encrypted
	calls := 0
	svc.authorize = func(_ context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
		calls++
		if in.MailURL != "" || in.WorkspaceID != "team-1" {
			t.Fatal("missing mailbox or workspace input changed")
		}
		return oauthimport.BrowserResult{Status: "manual_required", Reason: "mailbox_url_missing"}
	}
	for range 3 {
		svc.Tick(t.Context())
		svc.tick(t.Context(), true)
	}
	if calls != 1 || tokens.calls != 0 || store.cfg.State != "blocked" || store.cfg.Reason != "mailbox_url_missing" || store.cfg.NextRetryAt != nil || store.cfg.Encrypted != encrypted {
		t.Fatal("missing mailbox must block without repeated authorization or credential changes")
	}
	rows[0].MailURL = "https://url.swyel.com/json/synthetic/demo@example.com"
	if _, err = svc.Configure(t.Context(), 1, true, &rows[0]); err != nil {
		t.Fatal(err)
	}
	svc.authorize = original
	svc.Tick(t.Context())
	if tokens.calls != 1 || store.cfg.State != "succeeded" {
		t.Fatal("updated mailbox configuration did not resume authorization")
	}
}
