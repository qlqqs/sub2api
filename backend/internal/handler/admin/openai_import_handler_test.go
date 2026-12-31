package admin

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/oauthimport"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

type importAdmin struct {
	service.AdminService
	existing bool
	accounts []service.Account
	saved    *service.CreateAccountInput
	proxy    *service.Proxy
}

func (a *importAdmin) ListAccounts(context.Context, int, int, string, string, string, string, int64, string, string, string) ([]service.Account, int64, error) {
	if a.accounts != nil {
		return a.accounts, int64(len(a.accounts)), nil
	}
	if a.existing {
		return []service.Account{{ID: 8, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: map[string]any{"email": "demo@example.com", "chatgpt_account_id": "workspace-one"}}}, 1, nil
	}
	return nil, 0, nil
}
func (a *importAdmin) CreateAccount(_ context.Context, in *service.CreateAccountInput) (*service.Account, error) {
	a.saved = in
	return &service.Account{ID: 9}, nil
}

type importTestManager struct {
	admin        *importAdmin
	saveError    error
	result       oauthimport.Result
	input        *service.OAuthImportSaveInput
	recovered    oauthimport.Job
	recoverError error
}

func (m *importTestManager) Save(ctx context.Context, in service.OAuthImportSaveInput) (oauthimport.Result, error) {
	m.input = &in
	if m.saveError != nil {
		return oauthimport.Result{}, m.saveError
	}
	if m.result.State != "" {
		return m.result, nil
	}
	a, err := m.admin.CreateAccount(ctx, in.Create)
	if err != nil {
		return oauthimport.Result{}, err
	}
	return oauthimport.Result{State: "succeeded", AccountID: a.ID, Action: "created", WorkspaceID: in.Identity.WorkspaceID, Verification: "verified"}, nil
}
func (m *importTestManager) Reconcile(context.Context, int64, string) (oauthimport.Job, error) {
	if m.recovered.ID != "" {
		return m.recovered, nil
	}
	return oauthimport.Job{}, oauthimport.ErrNotFound
}
func (m *importTestManager) Recover(context.Context, int64, string) (oauthimport.Job, error) {
	if m.recoverError != nil {
		return oauthimport.Job{}, m.recoverError
	}
	if m.recovered.ID != "" {
		return m.recovered, nil
	}
	return oauthimport.Job{}, oauthimport.ErrNotFound
}

type importTokens struct {
	service.OpenAIOAuthClient
	email         string
	workspace     string
	observedProxy *string
}

func (a importTokens) ExchangeCode(_ context.Context, code, verifier, redirect, proxy, client string) (*openai.TokenResponse, error) {
	if a.observedProxy != nil {
		*a.observedProxy = proxy
	}
	workspace := a.workspace
	if workspace == "" {
		workspace = "workspace-one"
	}
	raw, _ := json.Marshal(map[string]any{"email": a.email, "https://api.openai.com/auth": map[string]any{"chatgpt_account_id": workspace}})
	return &openai.TokenResponse{AccessToken: "synthetic-access", RefreshToken: "synthetic-refresh", IDToken: "e30." + base64.RawURLEncoding.EncodeToString(raw) + ".synthetic", ExpiresIn: 3600}, nil
}
func TestOAuthImportRowSaveAndAccountIdentity(t *testing.T) {
	for _, tc := range []struct {
		email, want string
		existing    bool
	}{{"demo@example.com", "succeeded", false}, {"other@example.com", "failed", false}, {"demo@example.com", "skipped", true}} {
		t.Run(tc.want, func(t *testing.T) {
			proxy := &service.Proxy{ID: 42, Protocol: "http", Host: "proxy.example", Port: 8080, Status: "active"}
			admin := &importAdmin{existing: tc.existing, proxy: proxy}
			h := NewOpenAIOAuthHandler(service.NewOpenAIOAuthService(&importProxyRepo{current: proxy}, importTokens{email: tc.email}), admin, nil, nil)
			called := false
			h.SetImportAccounts(&importTestManager{admin: admin})
			h.importAuthorize = func(_ context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
				called = true
				u, err := url.Parse(in.AuthURL)
				if err != nil {
					t.Fatal(err)
				}
				return oauthimport.BrowserResult{Status: "authorized", Code: "synthetic-code", State: u.Query().Get("state")}
			}
			e := oauthimport.Entry{Email: "demo@example.com", Password: "synthetic-password", TOTP: "synthetic-totp", MailURL: "synthetic-mail"}
			r := h.runImportRow(context.Background(), e, oauthimport.Options{Concurrency: 10, Priority: 1, ProxyID: &proxy.ID}, func(string) {})
			if r.State != tc.want {
				t.Fatalf("state %s reason %s", r.State, r.Reason)
			}
			if tc.existing && called {
				t.Fatal("duplicate initiated authorization")
			}
			if tc.want == "succeeded" {
				if admin.saved == nil || admin.saved.Name != e.Email || admin.saved.Concurrency != 10 {
					t.Fatal("account configuration lost")
				}
				raw, _ := json.Marshal(admin.saved)
				if strings.Contains(string(raw), "synthetic-password") || strings.Contains(string(raw), "synthetic-totp") || strings.Contains(string(raw), "synthetic-mail") {
					t.Fatal("login secrets persisted")
				}
			} else if admin.saved != nil {
				t.Fatal("invalid or duplicate account saved")
			}
		})
	}
}
func TestOAuthImportEndpointOwnership(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewOpenAIOAuthHandler(nil, nil, nil, nil)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		if c.GetHeader("X-Test-Owner") == "yes" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
		}
	})
	r.GET("/jobs/:job", h.GetImport)
	r.DELETE("/jobs/:job", h.CancelImport)
	r.GET("/capability", h.ImportCapability)
	for _, method := range []string{"GET", "DELETE"} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/jobs/unknown", nil)
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatal("missing auth accepted")
		}
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(method, "/jobs/unknown", nil)
		req.Header.Set("X-Test-Owner", "yes")
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatal("missing job disclosed")
		}
	}
}

func (a *importAdmin) GetProxy(_ context.Context, id int64) (*service.Proxy, error) {
	if a.proxy == nil || a.proxy.ID != id {
		return nil, errors.New("proxy missing")
	}
	p := *a.proxy
	return &p, nil
}

type importProxyRepo struct {
	service.ProxyRepository
	current *service.Proxy
	reads   int
}

func (r *importProxyRepo) GetByID(_ context.Context, id int64) (*service.Proxy, error) {
	r.reads++
	if r.current == nil || r.current.ID != id {
		return nil, errors.New("proxy missing")
	}
	p := *r.current
	return &p, nil
}
func TestOAuthImportFixedProxyAcrossAuthorizationAndSave(t *testing.T) {
	for _, change := range []bool{false, true} {
		t.Run(fmt.Sprint(change), func(t *testing.T) {
			proxy := &service.Proxy{ID: 42, Name: "synthetic-proxy", Protocol: "http", Host: "proxy.example", Port: 8080, Status: "active"}
			originalURL := proxy.URL()
			repo := &importProxyRepo{current: proxy}
			admin := &importAdmin{proxy: proxy}
			var exchangedThrough string
			h := NewOpenAIOAuthHandler(service.NewOpenAIOAuthService(repo, importTokens{email: "demo@example.com", observedProxy: &exchangedThrough}), admin, nil, nil)
			h.SetImportAccounts(&importTestManager{admin: admin})
			h.importAuthorize = func(_ context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
				if in.ProxyURL != originalURL {
					t.Fatal("browser proxy differs from assigned proxy")
				}
				u, _ := url.Parse(in.AuthURL)
				if change {
					proxy.Port = 8081
				}
				return oauthimport.BrowserResult{Status: "authorized", Code: "synthetic-code", State: u.Query().Get("state")}
			}
			id := proxy.ID
			result := h.runImportRow(context.Background(), oauthimport.Entry{Email: "demo@example.com", ProxyID: id}, oauthimport.Options{ProxyID: &id, Concurrency: 10}, func(string) {})
			if change {
				if result.State != "failed" || result.Reason != "proxy_changed" || admin.saved != nil || exchangedThrough != "" {
					t.Fatal("proxy change allowed authorization or save")
				}
			} else {
				if result.State != "succeeded" || admin.saved == nil || admin.saved.ProxyID == nil || *admin.saved.ProxyID != id {
					t.Fatal("account lost proxy assignment")
				}
				if exchangedThrough != originalURL || repo.reads != 1 {
					t.Fatal("token exchange did not use the captured proxy")
				}
			}
		})
	}
}

func TestOAuthImportDoesNotAuthorizeWithoutAssignedProxy(t *testing.T) {
	h := NewOpenAIOAuthHandler(nil, &importAdmin{}, nil, nil)
	h.importAuthorize = func(context.Context, oauthimport.BrowserInput) oauthimport.BrowserResult {
		t.Fatal("unexpected direct authorization")
		return oauthimport.BrowserResult{}
	}
	r := h.runImportRow(context.Background(), oauthimport.Entry{Email: "demo@example.com"}, oauthimport.Options{}, func(string) {})
	if r.State != "failed" || r.Reason != "proxy_unavailable" {
		t.Fatal("missing proxy did not fail closed")
	}
}

func TestOAuthImportWorkspaceScopedMatchingAndUpdate(t *testing.T) {
	for _, tc := range []struct {
		name, mode, target, tokenWorkspace, reason string
		duplicate, wrongProxy                      bool
		groups                                     []int64
		wantAuth                                   bool
	}{
		{name: "same workspace skip", target: "workspace-one", reason: "already_exists", groups: []int64{10}},
		{name: "different workspace creates", target: "workspace-two", tokenWorkspace: "workspace-two", groups: []int64{10}, wantAuth: true},
		{name: "different group creates", target: "workspace-one", groups: []int64{20}, wantAuth: true},
		{name: "update original proxy", mode: "update", groups: []int64{10}, wantAuth: true},
		{name: "update proxy mismatch", mode: "update", wrongProxy: true, groups: []int64{10}, reason: "fixed_proxy_mismatch"},
		{name: "ambiguous identity", duplicate: true, groups: []int64{10}, reason: "account_ambiguous"},
		{name: "token identity mismatch", mode: "update", tokenWorkspace: "workspace-two", groups: []int64{10}, wantAuth: true, reason: "workspace_mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proxy := &service.Proxy{ID: 42, Protocol: "http", Host: "proxy.example", Port: 8080, Status: "active"}
			original := int64(42)
			if tc.wrongProxy {
				original = 43
			}
			a := service.Account{ID: 88, Platform: "openai", Type: "oauth", ProxyID: &original, GroupIDs: []int64{10}, Credentials: map[string]any{"email": "demo@example.com", "chatgpt_account_id": "workspace-one", "refresh_token": "old", "model_mapping": map[string]any{"one": "two"}}}
			admin := &importAdmin{proxy: proxy, accounts: []service.Account{a}}
			if tc.duplicate {
				other := a
				other.ID = 89
				admin.accounts = append(admin.accounts, other)
			}
			h := NewOpenAIOAuthHandler(service.NewOpenAIOAuthService(&importProxyRepo{current: proxy}, importTokens{email: "demo@example.com", workspace: tc.tokenWorkspace}), admin, nil, nil)
			manager := &importTestManager{admin: admin}
			if tc.mode == "update" {
				manager.result = oauthimport.Result{State: "succeeded", Action: "updated", AccountID: 88}
			}
			h.SetImportAccounts(manager)
			calls := 0
			h.importAuthorize = func(_ context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
				calls++
				expected := tc.target
				if tc.mode == "update" {
					expected = "workspace-one"
				}
				if in.WorkspaceID != expected {
					t.Fatalf("target workspace %q expected %q", in.WorkspaceID, expected)
				}
				u, _ := url.Parse(in.AuthURL)
				return oauthimport.BrowserResult{Status: "authorized", Code: "synthetic", State: u.Query().Get("state")}
			}
			result := h.runImportRow(t.Context(), oauthimport.Entry{Line: 1, Email: "demo@example.com"}, oauthimport.Options{ProxyID: &proxy.ID, GroupIDs: tc.groups, ExistingMode: tc.mode, WorkspaceID: tc.target}, func(string) {})
			if (calls > 0) != tc.wantAuth {
				t.Fatalf("unexpected authorization calls %d", calls)
			}
			if result.Reason != tc.reason {
				t.Fatalf("reason %q expected %q", result.Reason, tc.reason)
			}
			if tc.reason == "" && result.State != "succeeded" {
				t.Fatalf("unexpected state %s", result.State)
			}
			if tc.name == "update original proxy" {
				if admin.saved != nil || manager.input.ExpectedAccountID != 88 || manager.input.ExpectedCredentials != service.OAuthCredentialsFingerprint(a.Credentials) {
					t.Fatal("existing-account snapshot not preserved")
				}
			}
		})
	}
}
func TestOAuthImportLostSaveAcknowledgementReconcilesWithoutLoginReplay(t *testing.T) {
	proxy := &service.Proxy{ID: 42, Protocol: "http", Host: "proxy.example", Port: 8080, Status: "active"}
	admin := &importAdmin{proxy: proxy}
	h := NewOpenAIOAuthHandler(service.NewOpenAIOAuthService(&importProxyRepo{current: proxy}, importTokens{email: "demo@example.com"}), admin, nil, nil)
	manager := &importTestManager{admin: admin, saveError: errors.New("commit acknowledgement lost"), recovered: oauthimport.Job{ID: "job", Rows: []oauthimport.Result{{Line: 1, State: "succeeded", AccountID: 99, Action: "created", Verification: "verified"}}}}
	h.SetImportAccounts(manager)
	calls := 0
	h.importAuthorize = func(_ context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
		calls++
		u, _ := url.Parse(in.AuthURL)
		return oauthimport.BrowserResult{Status: "authorized", Code: "synthetic", State: u.Query().Get("state")}
	}
	result := h.runImportRow(t.Context(), oauthimport.Entry{Line: 1, Email: "demo@example.com"}, oauthimport.Options{ProxyID: &proxy.ID, JobID: "job", OwnerID: 1, AutoRelogin: true}, func(string) {})
	if result.State != "succeeded" || result.AccountID != 99 || calls != 1 || result.Reason != "auto_relogin_setup_failed" {
		t.Fatal("save acknowledgement loss was not reconciled")
	}
	manager.recovered = oauthimport.Job{}
	result = h.runImportRow(t.Context(), oauthimport.Entry{Line: 1, Email: "demo@example.com"}, oauthimport.Options{ProxyID: &proxy.ID, JobID: "job2", OwnerID: 1}, func(string) {})
	if result.State != "unconfirmed" || result.Reason != "save_unconfirmed" || calls != 2 {
		t.Fatal("uncertain save was not kept for review")
	}
}

func TestOAuthImportReadBackFailureDoesNotBecomeNotFound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewOpenAIOAuthHandler(nil, nil, nil, nil)
	h.SetImportAccounts(&importTestManager{recoverError: errors.New("database unavailable")})
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7}) })
	r.GET("/jobs/:job", h.GetImport)
	response := httptest.NewRecorder()
	r.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/jobs/00000000-0000-0000-0000-000000000001", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("transient readback returned %d", response.Code)
	}
}

func TestOAuthImportPreservesOtherAuthorizationMethods(t *testing.T) {
	for _, mode := range []string{service.OpenAIAuthModePersonalAccessToken, service.OpenAIAuthModeAgentIdentity} {
		proxy := &service.Proxy{ID: 42}
		admin := &importAdmin{accounts: []service.Account{{ID: 88, Platform: "openai", Type: "oauth", ProxyID: &proxy.ID, Credentials: map[string]any{"email": "demo@example.com", "chatgpt_account_id": "workspace-one", "auth_mode": mode}}}}
		h := NewOpenAIOAuthHandler(nil, admin, nil, nil)
		h.importAuthorize = func(context.Context, oauthimport.BrowserInput) oauthimport.BrowserResult {
			t.Fatal("non-password authorization method reached browser")
			return oauthimport.BrowserResult{}
		}
		result := h.runImportRow(t.Context(), oauthimport.Entry{Email: "demo@example.com"}, oauthimport.Options{ExistingMode: "update", ProxyID: &proxy.ID}, func(string) {})
		if result.Reason != "account_type_unsupported" {
			t.Fatalf("unexpected result for %s: %s", mode, result.Reason)
		}
	}
}

func TestOAuthImportReportsAuthorizationHTTPFailureWithoutSaving(t *testing.T) {
	proxy := &service.Proxy{ID: 42, Protocol: "http", Host: "proxy.example", Port: 8080, Status: "active"}
	admin := &importAdmin{proxy: proxy}
	oauth := service.NewOpenAIOAuthService(&importProxyRepo{current: proxy}, importTokens{})
	defer oauth.Stop()
	h := NewOpenAIOAuthHandler(oauth, admin, nil, nil)
	h.SetImportAccounts(&importTestManager{admin: admin})
	h.importAuthorize = func(_ context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
		in.OnProgress("opening_authorization")
		return oauthimport.BrowserResult{Status: "browser_failed", Reason: "auth_http_error", HTTPStatus: 403}
	}
	var stages []string
	result := h.runImportRow(t.Context(), oauthimport.Entry{Email: "demo@example.com"}, oauthimport.Options{ProxyID: &proxy.ID}, func(stage string) { stages = append(stages, stage) })
	if result.State != "failed" || result.Reason != "auth_http_error" || result.HTTPStatus != 403 {
		t.Fatalf("unexpected bounded diagnostic: state=%s reason=%s http=%d", result.State, result.Reason, result.HTTPStatus)
	}
	if admin.saved != nil {
		t.Fatal("failed authorization must not save an account")
	}
	if len(stages) < 1 || stages[len(stages)-1] != "opening_authorization" {
		t.Fatal("browser stage was not forwarded")
	}
}

func TestOAuthImportWorkspaceTypeIsForwardedAndVerified(t *testing.T) {
	for _, tc := range []struct {
		name, wanted, kind, state, reason string
		catalogOnly                       bool
	}{
		{"team", "business", "business", "succeeded", "", false},
		{"personal", "personal", "personal", "succeeded", "", false},
		{"catalog", "business", "business", "succeeded", "", true},
		{"wrong type", "business", "personal", "manual_required", "workspace_type_mismatch", false},
		{"unknown type", "business", "", "manual_required", "workspace_type_unconfirmed", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proxy := &service.Proxy{ID: 42, Protocol: "http", Host: "proxy.example", Port: 8080, Status: "active"}
			admin := &importAdmin{proxy: proxy}
			oauth := service.NewOpenAIOAuthService(&importProxyRepo{current: proxy}, importTokens{email: "demo@example.com"})
			defer oauth.Stop()
			h := NewOpenAIOAuthHandler(oauth, admin, nil, nil)
			h.SetImportAccounts(&importTestManager{admin: admin})
			h.importAuthorize = func(_ context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
				if in.WorkspaceType != tc.wanted {
					t.Fatalf("preference not forwarded")
				}
				authURL, _ := url.Parse(in.AuthURL)
				result := oauthimport.BrowserResult{Status: "authorized", Code: "synthetic", State: authURL.Query().Get("state"), WorkspaceID: "workspace-one", WorkspaceKind: tc.kind}
				if tc.catalogOnly {
					result.WorkspaceID = ""
					result.WorkspaceKind = ""
					result.Workspaces = []oauthimport.Workspace{{ID: "workspace-one", Kind: tc.kind}}
				}
				return result
			}
			result := h.runImportRow(t.Context(), oauthimport.Entry{Email: "demo@example.com"}, oauthimport.Options{ProxyID: &proxy.ID, WorkspaceType: tc.wanted}, func(string) {})
			if result.State != tc.state || result.Reason != tc.reason {
				t.Fatalf("unexpected result %s %s", result.State, result.Reason)
			}
			if tc.state != "succeeded" && admin.saved != nil {
				t.Fatal("account saved with the wrong workspace type")
			}
		})
	}
}

func TestOAuthImportRejectsUnknownWorkspaceTypeBeforeAuthorization(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewOpenAIOAuthHandler(nil, nil, nil, nil)
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2}) })
	router.POST("/jobs", h.StartImport)
	req := httptest.NewRequest("POST", "/jobs", strings.NewReader(`{"id":"12345678-1234-4234-8234-123456789abc","concurrency":1,"workspace_type":"invalid"}`))
	req.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, req)
	if response.Code != 400 {
		t.Fatalf("invalid type accepted: %d", response.Code)
	}
}

func TestOAuthImportUpdateRetainsOriginalWorkspaceDespiteDefaultType(t *testing.T) {
	proxy := &service.Proxy{ID: 42, Protocol: "http", Host: "proxy.example", Port: 8080, Status: "active"}
	account := service.Account{ID: 8, Platform: "openai", Type: "oauth", ProxyID: &proxy.ID, Credentials: map[string]any{"email": "demo@example.com", "chatgpt_account_id": "personal-id"}}
	admin := &importAdmin{proxy: proxy, accounts: []service.Account{account}}
	oauth := service.NewOpenAIOAuthService(&importProxyRepo{current: proxy}, importTokens{email: "demo@example.com", workspace: "personal-id"})
	defer oauth.Stop()
	h := NewOpenAIOAuthHandler(oauth, admin, nil, nil)
	manager := &importTestManager{admin: admin}
	h.SetImportAccounts(manager)
	h.importAuthorize = func(_ context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
		if in.WorkspaceID != "personal-id" || in.WorkspaceType != "" {
			t.Fatal("existing account workspace was changed")
		}
		authURL, _ := url.Parse(in.AuthURL)
		return oauthimport.BrowserResult{Status: "authorized", Code: "synthetic", State: authURL.Query().Get("state"), WorkspaceID: "personal-id", WorkspaceKind: "personal"}
	}
	result := h.runImportRow(t.Context(), oauthimport.Entry{Email: "demo@example.com"}, oauthimport.Options{ProxyID: &proxy.ID, WorkspaceType: "business", ExistingMode: "update"}, func(string) {})
	if result.State != "succeeded" || manager.input == nil || manager.input.ExpectedAccountID != 8 {
		t.Fatal("existing identity was not retained")
	}
}

func TestImportRetryBindingStopsConfigurationChanges(t *testing.T) {
	for _, change := range []string{"none", "proxy", "credentials", "workspace", "account", "removed"} {
		t.Run(change, func(t *testing.T) {
			proxy := &service.Proxy{ID: 42, Protocol: "http", Host: "proxy.example", Port: 8080, Status: "active"}
			admin := &importAdmin{proxy: proxy, accounts: []service.Account{{ID: 8, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, ProxyID: &proxy.ID, Credentials: map[string]any{"email": "demo@example.com", "chatgpt_account_id": "workspace-one", "refresh_token": "synthetic-old"}}}}
			h := NewOpenAIOAuthHandler(service.NewOpenAIOAuthService(&importProxyRepo{current: proxy}, importTokens{}), admin, nil, nil)
			calls := 0
			h.importAuthorize = func(_ context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
				calls++
				if in.WorkspaceID != "workspace-one" || in.ProxyURL != proxy.URL() {
					t.Fatal("binding changed")
				}
				return oauthimport.BrowserResult{Status: "browser_failed", Reason: "auth_http_error", HTTPStatus: 503}
			}
			opts := oauthimport.Options{ExistingMode: "update", ProxyID: &proxy.ID, Binding: &oauthimport.AttemptBinding{}}
			entry := oauthimport.Entry{Email: "demo@example.com"}
			first := h.runImportRow(t.Context(), entry, opts, func(string) {})
			if first.Reason != "auth_http_error" || !opts.Binding.Bound {
				t.Fatalf("first attempt %s", first.Reason)
			}
			switch change {
			case "proxy":
				proxy.Port++
			case "credentials":
				admin.accounts[0].Credentials["refresh_token"] = "synthetic-new"
			case "workspace":
				admin.accounts[0].Credentials["chatgpt_account_id"] = "workspace-two"
			case "account":
				admin.accounts[0].ID++
			case "removed":
				admin.accounts = []service.Account{}
			}
			second := h.runImportRow(t.Context(), entry, opts, func(string) {})
			want, wantCalls := "configuration_changed", 1
			if change == "proxy" {
				want = "proxy_changed"
			}
			if change == "none" {
				want = "auth_http_error"
				wantCalls = 2
			}
			if second.Reason != want || calls != wantCalls {
				t.Fatalf("reason=%s calls=%d", second.Reason, calls)
			}
		})
	}
}

func TestOAuthImportMissingMailboxCannotSaveOrEnableRelogin(t *testing.T) {
	proxy := &service.Proxy{ID: 42, Protocol: "http", Host: "proxy.example", Port: 8080, Status: "active"}
	admin := &importAdmin{proxy: proxy}
	oauth := service.NewOpenAIOAuthService(&importProxyRepo{current: proxy}, importTokens{email: "demo@example.com"})
	t.Cleanup(oauth.Stop)
	h := NewOpenAIOAuthHandler(oauth, admin, nil, nil)
	manager := &importTestManager{admin: admin}
	h.SetImportAccounts(manager)
	h.importAuthorize = func(_ context.Context, in oauthimport.BrowserInput) oauthimport.BrowserResult {
		if in.MailURL != "" || in.TOTP != "JBSWY3DPEHPK3PXP" || in.ProxyURL != proxy.URL() {
			t.Fatal("three-field login input changed")
		}
		return oauthimport.BrowserResult{Status: "manual_required", Reason: "mailbox_url_missing"}
	}
	entries, err := oauthimport.Parse("demo@example.com----synthetic-password----JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatal(err)
	}
	result := h.runImportRow(t.Context(), entries[0], oauthimport.Options{ProxyID: &proxy.ID, AutoRelogin: true}, func(string) {})
	if result.State != "manual_required" || result.Reason != "mailbox_url_missing" || result.AccountID != 0 || manager.input != nil || admin.saved != nil {
		t.Fatal("missing mailbox must stop before save or automatic-relogin setup")
	}
}
