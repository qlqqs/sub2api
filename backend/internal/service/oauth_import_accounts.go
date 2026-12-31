package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/oauthimport"
	"github.com/google/uuid"
)

// OAuthImportIdentity follows gpt-auth-bridge's email + workspace + group
// matching rule. Only the native host writes credentials and owns the proxy.
type OAuthImportIdentity struct {
	Email       string
	WorkspaceID string
	GroupIDs    []int64
}

func OAuthAccountWorkspaceID(a *Account) string {
	if a == nil {
		return ""
	}
	if id := strings.TrimSpace(a.GetCredential("chatgpt_account_id")); id != "" {
		return id
	}
	return strings.TrimSpace(a.GetCredential("account_id"))
}
func MatchesOAuthImport(a *Account, identity OAuthImportIdentity) bool {
	if a == nil || a.Platform != PlatformOpenAI || a.Type != AccountTypeOAuth || a.IsShadow() || !strings.EqualFold(a.GetCredential("email"), identity.Email) {
		return false
	}
	if identity.WorkspaceID != "" && OAuthAccountWorkspaceID(a) != identity.WorkspaceID {
		return false
	}
	if len(identity.GroupIDs) == 0 {
		return len(a.GroupIDs) == 0
	}
	for _, wanted := range identity.GroupIDs {
		for _, actual := range a.GroupIDs {
			if actual == wanted {
				return true
			}
		}
	}
	return false
}
func OAuthCredentialsFingerprint(credentials map[string]any) string {
	raw, err := json.Marshal(credentials)
	if err != nil {
		return ""
	}
	digest := sha256.Sum256(raw)
	clear(raw)
	return hex.EncodeToString(digest[:])
}

// A receipt fingerprints only the token payload that was written. Native token
// refresh changing it is reported as a later change, never replayed as a login.
func OAuthImportTokenFingerprint(credentials map[string]any) string {
	selected := map[string]any{}
	for _, key := range []string{"access_token", "refresh_token", "id_token", "client_id", "email", "chatgpt_account_id"} {
		selected[key] = credentials[key]
	}
	return OAuthCredentialsFingerprint(selected)
}

type OAuthImportSaveInput struct {
	OwnerID             int64
	JobID               string
	Line                int
	TotalRows           int
	Identity            OAuthImportIdentity
	Mode                string
	ProxyID             int64
	ProxyURL            string
	ExpectedAccountID   int64
	ExpectedCredentials string
	Credentials         map[string]any
	Create              *CreateAccountInput
	WorkspaceKind       string
}
type OAuthImportReceipt struct {
	Result           oauthimport.Result
	OwnerID          int64
	JobID            string
	TotalRows        int
	TokenFingerprint string
	CacheSynced      bool
	GroupIDs         []int64
}
type OAuthImportAccountStore interface {
	Save(context.Context, OAuthImportSaveInput, func(context.Context) (*Account, error)) (OAuthImportReceipt, error)
	Receipts(context.Context, int64, string) ([]OAuthImportReceipt, error)
	Confirm(context.Context, OAuthImportReceipt) error
}

var (
	ErrOAuthImportAmbiguous     = errors.New("oauth import identity ambiguous")
	ErrOAuthImportChanged       = errors.New("oauth import configuration changed")
	ErrOAuthImportProxyMismatch = errors.New("oauth import fixed proxy mismatch")
)

type OAuthImportAccountService struct {
	store     OAuthImportAccountStore
	admin     AdminService
	accounts  AccountRepository
	tokens    TokenCacheInvalidator
	scheduler SchedulerCache
}

func NewOAuthImportAccountService(store OAuthImportAccountStore, admin AdminService, accounts AccountRepository, tokens TokenCacheInvalidator, scheduler SchedulerCache) *OAuthImportAccountService {
	return &OAuthImportAccountService{store: store, admin: admin, accounts: accounts, tokens: tokens, scheduler: scheduler}
}
func (s *OAuthImportAccountService) Save(ctx context.Context, in OAuthImportSaveInput) (oauthimport.Result, error) {
	_, idErr := uuid.Parse(in.JobID)
	if in.OwnerID <= 0 || idErr != nil || in.Line <= 0 || in.TotalRows < 1 || in.TotalRows > 100 || in.Create == nil || strings.TrimSpace(in.Identity.WorkspaceID) == "" || (in.Mode != "skip" && in.Mode != "update") {
		return oauthimport.Result{}, ErrOAuthImportChanged
	}
	auth := &Account{Credentials: in.Credentials}
	if !strings.EqualFold(auth.GetCredential("email"), in.Identity.Email) || auth.GetCredential("chatgpt_account_id") != in.Identity.WorkspaceID || auth.GetCredential("access_token") == "" || auth.GetCredential("refresh_token") == "" {
		return oauthimport.Result{}, ErrOAuthImportChanged
	}
	sanitized := map[string]any{}
	for _, key := range []string{"access_token", "refresh_token", "id_token", "client_id", "email", "chatgpt_account_id", "chatgpt_user_id", "organization_id", "plan_type", "expires_at", "subscription_expires_at"} {
		if value, ok := in.Credentials[key]; ok {
			sanitized[key] = value
		}
	}
	in.Credentials = sanitized
	createInput := *in.Create
	createInput.Credentials = sanitized
	in.Create = &createInput
	receipt, err := s.store.Save(ctx, in, func(txCtx context.Context) (*Account, error) { return s.admin.CreateAccount(txCtx, in.Create) })
	if err != nil {
		return oauthimport.Result{}, err
	}
	return s.verify(ctx, receipt, true), nil
}
func (s *OAuthImportAccountService) verify(ctx context.Context, receipt OAuthImportReceipt, syncCache bool) oauthimport.Result {
	result := receipt.Result
	result.Verification = "pending"
	a, err := s.accounts.GetByID(ctx, result.AccountID)
	if err != nil || a == nil {
		result.State = "unconfirmed"
		result.Reason = "save_unconfirmed"
		return result
	}
	identity := OAuthImportIdentity{Email: result.Email, WorkspaceID: result.WorkspaceID, GroupIDs: receipt.GroupIDs}
	if !MatchesOAuthImport(a, identity) || a.ProxyID == nil || *a.ProxyID != result.ProxyID {
		result.State = "unconfirmed"
		result.Verification = "changed"
		result.Reason = "saved_configuration_changed"
		return result
	}
	if result.Action != "skipped" && OAuthImportTokenFingerprint(a.Credentials) != receipt.TokenFingerprint {
		result.State = "unconfirmed"
		result.Verification = "changed"
		result.Reason = "saved_credentials_changed"
		return result
	}
	// A read-back or cache failure is a reconciliation task, never another grant.
	if result.Action != "skipped" && !receipt.CacheSynced {
		if !syncCache {
			result.State = "unconfirmed"
			result.Reason = "cache_sync_pending"
			return result
		}
		if s.tokens != nil {
			if err := s.tokens.InvalidateToken(ctx, a); err != nil {
				result.State = "unconfirmed"
				result.Reason = "cache_sync_pending"
				return result
			}
		}
		if s.scheduler != nil {
			if err := s.scheduler.SetAccount(ctx, a); err != nil {
				result.State = "unconfirmed"
				result.Reason = "cache_sync_pending"
				return result
			}
		}
	}
	if !receipt.CacheSynced && syncCache {
		if err := s.store.Confirm(ctx, receipt); err != nil {
			result.State = "unconfirmed"
			result.Reason = "save_unconfirmed"
			return result
		}
	}
	result.Verification = "verified"
	if result.Action == "skipped" {
		result.State = "skipped"
		result.Reason = "already_exists"
	} else {
		result.State = "succeeded"
		result.Reason = ""
	}
	return result
}
func (s *OAuthImportAccountService) Reconcile(ctx context.Context, owner int64, job string) (oauthimport.Job, error) {
	return s.recover(ctx, owner, job, true)
}
func (s *OAuthImportAccountService) Recover(ctx context.Context, owner int64, job string) (oauthimport.Job, error) {
	return s.recover(ctx, owner, job, false)
}
func (s *OAuthImportAccountService) recover(ctx context.Context, owner int64, job string, syncCache bool) (oauthimport.Job, error) {
	receipts, err := s.store.Receipts(ctx, owner, job)
	if err != nil {
		return oauthimport.Job{}, err
	}
	if len(receipts) == 0 {
		return oauthimport.Job{}, oauthimport.ErrNotFound
	}
	result := oauthimport.Job{ID: job, Done: true, Recovered: true}
	for _, receipt := range receipts {
		result.Rows = append(result.Rows, s.verify(ctx, receipt, syncCache))
		if receipt.TotalRows > result.TotalRows {
			result.TotalRows = receipt.TotalRows
		}
	}
	return result, nil
}

// ImportJobStore exposes the same repository's credential-free execution state.
func (s *OAuthImportAccountService) ImportJobStore() oauthimport.JobStore {
	store, _ := s.store.(oauthimport.JobStore)
	return store
}
