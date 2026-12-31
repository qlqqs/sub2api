package admin

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/oauthimport"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type importAccountManager interface {
	Save(context.Context, service.OAuthImportSaveInput) (oauthimport.Result, error)
	Reconcile(context.Context, int64, string) (oauthimport.Job, error)
	Recover(context.Context, int64, string) (oauthimport.Job, error)
}

func (h *OpenAIOAuthHandler) SetImportAccounts(accounts importAccountManager) {
	h.importAccounts = accounts
}

var importWorkspaceID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:-]{0,127}$`)

func (h *OpenAIOAuthHandler) imports() *oauthimport.Queue {
	h.importOnce.Do(func() {
		h.importQueue = oauthimport.NewQueue(h.runImportRow)
		if provider, ok := h.importAccounts.(interface{ ImportJobStore() oauthimport.JobStore }); ok {
			h.importQueue.SetJobStore(provider.ImportJobStore())
		}
	})
	return h.importQueue
}
func importOwner(c *gin.Context) (int64, bool) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok || subject.UserID <= 0 || adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Error(c, http.StatusForbidden, "需要完整管理员权限")
		return 0, false
	}
	c.Header("Cache-Control", "no-store")
	return subject.UserID, true
}
func (h *OpenAIOAuthHandler) ImportCapability(c *gin.Context) {
	if _, ok := importOwner(c); !ok {
		return
	}
	response.Success(c, gin.H{"available": oauthimport.Available()})
}
func (h *OpenAIOAuthHandler) StartImport(c *gin.Context) {
	owner, ok := importOwner(c)
	if !ok {
		return
	}
	var req struct {
		ID   string `json:"id"`
		Text string `json:"text"`
		oauthimport.Options
		oauthimport.ProxyPlan
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 300*1024)
	if c.ShouldBindJSON(&req) != nil {
		response.BadRequest(c, "导入参数无效")
		return
	}
	id, err := uuid.Parse(req.ID)
	if err != nil || req.Concurrency < 1 || req.Concurrency > 1000 || req.Priority < 0 || len(req.GroupIDs) > 100 {
		response.BadRequest(c, "导入参数无效")
		return
	}
	if req.ExistingMode == "" {
		req.ExistingMode = "skip"
	}
	if req.WorkspaceType != "" && req.WorkspaceType != "personal" && req.WorkspaceType != "business" {
		response.BadRequest(c, "工作区类型无效")
		return
	}
	req.WorkspaceID = strings.TrimSpace(req.WorkspaceID)
	if (req.ExistingMode != "skip" && req.ExistingMode != "update") || (req.WorkspaceID != "" && !importWorkspaceID.MatchString(req.WorkspaceID)) {
		response.BadRequest(c, "账号处理方式或工作区 ID 无效")
		return
	}
	if existing, err := h.imports().Get(owner, id.String()); err == nil {
		response.Success(c, existing)
		return
	}
	if h.importAccounts == nil {
		response.Error(c, 503, "账号导入保存服务未就绪")
		return
	}
	if recovered, recoverErr := h.importAccounts.Recover(c.Request.Context(), owner, id.String()); recoverErr == nil {
		response.Success(c, recovered)
		return
	} else if !errors.Is(recoverErr, oauthimport.ErrNotFound) {
		response.Error(c, 503, "无法核对已有导入记录")
		return
	}
	if !oauthimport.Available() {
		response.Error(c, 503, "自动授权执行器未安装")
		return
	}
	rows, err := oauthimport.Parse(req.Text)
	if err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	if err := oauthimport.AllocateProxies(rows, req.ProxyPlan); err != nil {
		response.BadRequest(c, err.Error())
		return
	}
	checked := map[int64]bool{}
	for _, row := range rows {
		if checked[row.ProxyID] {
			continue
		}
		proxy, err := h.adminService.GetProxy(c.Request.Context(), row.ProxyID)
		if err != nil || proxy == nil || proxy.Status != "active" {
			response.BadRequest(c, "所选代理已失效，请重新确认分配")
			return
		}
		if proxy.Protocol != "http" && proxy.Protocol != "https" {
			response.BadRequest(c, "自动登录当前支持 HTTP/HTTPS 代理")
			return
		}
		checked[row.ProxyID] = true
	}

	if len(req.GroupIDs) == 0 {
		groups, err := h.adminService.GetAllGroupsByPlatform(c.Request.Context(), service.PlatformOpenAI)
		if err != nil {
			response.Error(c, 503, "无法读取默认分组")
			return
		}
		for _, g := range groups {
			if g.Name == "openai-default" && g.Status == service.StatusActive {
				req.GroupIDs = []int64{g.ID}
				break
			}
		}
	}
	if err := h.adminService.ValidateAccountGroupBindings(c.Request.Context(), req.GroupIDs); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	job, err := h.imports().Submit(c.Request.Context(), owner, id.String(), rows, req.Options)
	if errors.Is(err, oauthimport.ErrBusy) {
		response.Error(c, 409, "已有导入任务正在执行")
		return
	}
	if err != nil {
		response.Error(c, 409, "导入任务不可用")
		return
	}
	response.Success(c, job)
}
func (h *OpenAIOAuthHandler) GetImport(c *gin.Context) {
	owner, ok := importOwner(c)
	if !ok {
		return
	}
	jobID, parseErr := uuid.Parse(c.Param("job"))
	if parseErr != nil {
		response.Error(c, 404, "任务不存在")
		return
	}
	job, err := h.imports().Get(owner, jobID.String())
	if errors.Is(err, oauthimport.ErrNotFound) && h.importAccounts != nil {
		job, err = h.importAccounts.Recover(c.Request.Context(), owner, jobID.String())
	}
	if err != nil && !errors.Is(err, oauthimport.ErrNotFound) {
		response.Error(c, 503, "暂时无法读取保存记录，请稍后重试")
		return
	}
	if err != nil {
		response.Error(c, 404, "任务不存在或服务已重启，请检查账号列表")
		return
	}
	if job.Done && h.importAccounts != nil {
		if receipts, readErr := h.importAccounts.Recover(c.Request.Context(), owner, jobID.String()); readErr == nil {
			if merged, mergeErr := h.imports().Reconcile(owner, jobID.String(), receipts.Rows); mergeErr == nil {
				job = merged
			}
		}
	}
	response.Success(c, job)
}
func (h *OpenAIOAuthHandler) CancelImport(c *gin.Context) {
	owner, ok := importOwner(c)
	if !ok {
		return
	}
	if err := h.imports().Cancel(owner, c.Param("job")); err != nil {
		if !errors.Is(err, oauthimport.ErrNotFound) {
			response.Error(c, 503, "暂时无法取消任务，请稍后重试")
			return
		}
		response.Error(c, 404, "任务不存在")
		return
	}
	response.Success(c, gin.H{"cancel_requested": true})
}

// Reconciliation checks committed receipts and caches, never starts a browser.
func (h *OpenAIOAuthHandler) ReconcileImport(c *gin.Context) {
	owner, ok := importOwner(c)
	if !ok {
		return
	}
	id, err := uuid.Parse(c.Param("job"))
	if err != nil || h.importAccounts == nil {
		response.Error(c, 404, "任务不存在")
		return
	}
	current, currentErr := h.imports().Get(owner, id.String())
	if currentErr != nil && !errors.Is(currentErr, oauthimport.ErrNotFound) {
		response.Error(c, 503, "暂时无法读取任务状态，请稍后重试")
		return
	}
	if currentErr == nil && !current.Done {
		response.Error(c, 409, "请等待任务结束后核对")
		return
	}
	verified, err := h.importAccounts.Reconcile(c.Request.Context(), owner, id.String())
	if err != nil && !errors.Is(err, oauthimport.ErrNotFound) {
		response.Error(c, 503, "暂时无法核对保存结果，请稍后重试")
		return
	}
	if err != nil {
		response.Error(c, 404, "没有可核对的保存记录")
		return
	}
	if currentErr == nil {
		current, err = h.imports().Reconcile(owner, id.String(), verified.Rows)
		if err != nil {
			response.Error(c, 409, "任务状态已改变，请刷新")
			return
		}
		response.Success(c, current)
		return
	}
	response.Success(c, verified)
}

func (h *OpenAIOAuthHandler) importMatches(ctx context.Context, identity service.OAuthImportIdentity) ([]service.Account, error) {
	var matches []service.Account
	var expectedTotal int64 = -1
	for page := 1; ; page++ {
		accounts, total, err := h.adminService.ListAccounts(ctx, page, 200, service.PlatformOpenAI, service.AccountTypeOAuth, "", "", 0, "", "id", "asc")
		if err != nil {
			return nil, err
		}
		if expectedTotal >= 0 && expectedTotal != total {
			return nil, service.ErrOAuthImportChanged
		}
		expectedTotal = total
		for i := range accounts {
			if service.MatchesOAuthImport(&accounts[i], identity) {
				matches = append(matches, accounts[i])
			}
		}
		if len(accounts) == 0 || int64(page*200) >= total {
			return matches, nil
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
}
func (h *OpenAIOAuthHandler) runImportRow(ctx context.Context, e oauthimport.Entry, opts oauthimport.Options, stage func(string)) oauthimport.Result {
	fail := func(reason string) oauthimport.Result { return oauthimport.Result{State: "failed", Reason: reason} }
	stage("checking")
	identity := service.OAuthImportIdentity{Email: e.Email, WorkspaceID: opts.WorkspaceID, GroupIDs: opts.GroupIDs}
	matches, err := h.importMatches(ctx, identity)
	if err != nil {
		return fail("account_check_failed")
	}
	if len(matches) > 1 {
		return fail("account_ambiguous")
	}
	workspaceType := opts.WorkspaceType
	var existing *service.Account
	if len(matches) == 1 {
		existing = &matches[0]
		if opts.ExistingMode != "update" {
			return oauthimport.Result{State: "skipped", Reason: "already_exists", AccountID: existing.ID, WorkspaceID: service.OAuthAccountWorkspaceID(existing), Action: "skipped"}
		}
		if existing.IsOpenAIPersonalAccessToken() || existing.IsOpenAIAgentIdentity() {
			return fail("account_type_unsupported")
		}
		if existing.ProxyID == nil || opts.ProxyID == nil || *existing.ProxyID != *opts.ProxyID {
			return fail("fixed_proxy_mismatch")
		}
		identity.WorkspaceID = service.OAuthAccountWorkspaceID(existing)
		workspaceType = ""
		if identity.WorkspaceID == "" {
			return fail("workspace_unconfirmed")
		}
	}
	if opts.ProxyID == nil || *opts.ProxyID <= 0 {
		return fail("proxy_unavailable")
	}
	proxy, err := h.adminService.GetProxy(ctx, *opts.ProxyID)
	if err != nil || proxy == nil || proxy.Status != "active" {
		return fail("proxy_unavailable")
	}
	proxyURL := proxy.URL()
	// Keep the row tied to its first validated identity throughout retry waits.
	if opts.Binding != nil {
		binding := oauthimport.AttemptBinding{Bound: true, ProxyFingerprint: service.OAuthCredentialsFingerprint(map[string]any{"id": proxy.ID, "url": proxyURL}), WorkspaceID: identity.WorkspaceID, WorkspaceType: workspaceType}
		if existing != nil {
			binding.AccountID = existing.ID
			binding.CredentialsFingerprint = service.OAuthCredentialsFingerprint(existing.Credentials)
		}
		if opts.Binding.Bound {
			if opts.Binding.ProxyFingerprint != binding.ProxyFingerprint {
				return fail("proxy_changed")
			}
			if *opts.Binding != binding {
				return fail("configuration_changed")
			}
		} else {
			*opts.Binding = binding
		}
	}

	auth, err := h.openaiOAuthService.GenerateAuthURL(ctx, opts.ProxyID, "", service.PlatformOpenAI)
	if err != nil {
		return fail("authorization_failed")
	}
	defer h.openaiOAuthService.DiscardImportSession(auth.SessionID)
	sessionProxy, ok := h.openaiOAuthService.ImportSessionProxyURL(auth.SessionID)
	if !ok || sessionProxy != proxyURL {
		return fail("proxy_changed")
	}
	proxyUnchanged := func() bool {
		current, err := h.adminService.GetProxy(ctx, *opts.ProxyID)
		return err == nil && current != nil && current.Status == "active" && current.URL() == sessionProxy
	}
	stage("authorizing")
	authorize := h.importAuthorize
	if authorize == nil {
		authorize = oauthimport.Authorize
	}
	grant := authorize(ctx, oauthimport.BrowserInput{Entry: e, AuthURL: auth.AuthURL, ProxyURL: proxyURL, WorkspaceID: identity.WorkspaceID, WorkspaceType: workspaceType, OnProgress: stage})
	if grant.Status != "authorized" {
		result := fail(grant.FailureReason())
		result.HTTPStatus = grant.HTTPStatus
		result.Workspaces = grant.Workspaces
		if grant.Status == "manual_required" || strings.HasPrefix(grant.Status, "workspace_") {
			result.State = "manual_required"
		}
		return result
	}
	if ctx.Err() != nil {
		return fail("timeout")
	}
	if !proxyUnchanged() {
		return fail("proxy_changed")
	}
	stage("saving")
	token, err := h.openaiOAuthService.ExchangeCode(ctx, &service.OpenAIExchangeCodeInput{SessionID: auth.SessionID, Code: grant.Code, State: grant.State})
	if err != nil {
		return fail("token_exchange_failed")
	}
	if token.Email == "" || !strings.EqualFold(token.Email, e.Email) || token.AccessToken == "" || token.RefreshToken == "" {
		return fail("account_mismatch")
	}
	if !importWorkspaceID.MatchString(token.ChatGPTAccountID) {
		return fail("workspace_unconfirmed")
	}
	if (identity.WorkspaceID != "" && token.ChatGPTAccountID != identity.WorkspaceID) || (grant.WorkspaceID != "" && token.ChatGPTAccountID != grant.WorkspaceID) {
		return fail("workspace_mismatch")
	}
	if workspaceType != "" {
		kind := grant.WorkspaceKind
		if grant.WorkspaceID == "" {
			kind = ""
			for _, workspace := range grant.Workspaces {
				if workspace.ID == token.ChatGPTAccountID {
					kind = workspace.Kind
					break
				}
			}
		}
		if kind != workspaceType && (identity.WorkspaceID == "" || (kind != "" && kind != "unknown")) {
			reason := "workspace_type_mismatch"
			if kind == "" || kind == "unknown" {
				reason = "workspace_type_unconfirmed"
			}
			return oauthimport.Result{State: "manual_required", Reason: reason, Workspaces: grant.Workspaces}
		}
		grant.WorkspaceKind = kind
	}
	identity.WorkspaceID = token.ChatGPTAccountID
	if !proxyUnchanged() {
		return fail("proxy_changed")
	}
	credentials := h.openaiOAuthService.BuildAccountCredentials(token)
	input := service.OAuthImportSaveInput{OwnerID: opts.OwnerID, JobID: opts.JobID, Line: e.Line, TotalRows: opts.TotalRows, Identity: identity, Mode: opts.ExistingMode, ProxyID: *opts.ProxyID, ProxyURL: proxyURL, Credentials: credentials, WorkspaceKind: grant.WorkspaceKind,
		Create: &service.CreateAccountInput{Name: token.Email, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: credentials, ProxyID: opts.ProxyID, Concurrency: opts.Concurrency, Priority: opts.Priority, GroupIDs: opts.GroupIDs, SkipDefaultGroupBind: true}}
	if existing != nil {
		input.ExpectedAccountID = existing.ID
		input.ExpectedCredentials = service.OAuthCredentialsFingerprint(existing.Credentials)
	}
	if h.importAccounts == nil {
		return fail("account_save_failed")
	}
	result, err := h.importAccounts.Save(ctx, input)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrOAuthImportAmbiguous):
			return fail("account_ambiguous")
		case errors.Is(err, service.ErrOAuthImportProxyMismatch):
			return fail("proxy_changed")
		case errors.Is(err, service.ErrOAuthImportChanged):
			return fail("configuration_changed")
		}
		// A commit may have succeeded even if its acknowledgement was lost.
		readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		verified, readErr := h.importAccounts.Reconcile(readCtx, opts.OwnerID, opts.JobID)
		if readErr == nil {
			for _, row := range verified.Rows {
				if row.Line == e.Line {
					return h.finishImportRow(ctx, e, opts, row)
				}
			}
		}
		return oauthimport.Result{State: "unconfirmed", Reason: "save_unconfirmed", WorkspaceID: identity.WorkspaceID, Verification: "pending"}
	}
	return h.finishImportRow(ctx, e, opts, result)
}
func (h *OpenAIOAuthHandler) finishImportRow(ctx context.Context, e oauthimport.Entry, opts oauthimport.Options, result oauthimport.Result) oauthimport.Result {
	if opts.AutoRelogin && result.Action == "created" && result.State == "unconfirmed" {
		result.Warning = "auto_relogin_setup_failed"
	}
	if opts.AutoRelogin && result.State == "succeeded" && result.Action == "created" {
		if h.autoRelogin == nil {
			result.Reason = "auto_relogin_setup_failed"
		} else if _, err := h.autoRelogin.Configure(ctx, result.AccountID, true, &e); err != nil {
			result.Reason = "auto_relogin_setup_failed"
		}
	}
	return result
}
