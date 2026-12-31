package service

import (
	"context"
	"errors"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/oauthimport"
	"github.com/stretchr/testify/require"
)

func TestOAuthImportIdentityScope(t *testing.T) {
	proxy := int64(42)
	a := &Account{ID: 1, Platform: "openai", Type: "oauth", ProxyID: &proxy, GroupIDs: []int64{10, 11}, Credentials: map[string]any{"email": "Demo@example.com", "chatgpt_account_id": "workspace-one"}}
	require.True(t, MatchesOAuthImport(a, OAuthImportIdentity{"demo@example.com", "workspace-one", []int64{11}}))
	require.False(t, MatchesOAuthImport(a, OAuthImportIdentity{"demo@example.com", "workspace-two", []int64{11}}))
	require.False(t, MatchesOAuthImport(a, OAuthImportIdentity{"demo@example.com", "workspace-one", []int64{12}}))
	require.False(t, MatchesOAuthImport(a, OAuthImportIdentity{"demo@example.com", "workspace-one", nil}))
	a.ParentAccountID = &proxy
	require.False(t, MatchesOAuthImport(a, OAuthImportIdentity{"demo@example.com", "workspace-one", []int64{11}}))
}

type importReadBackAccounts struct {
	AccountRepository
	account *Account
	err     error
}

func (r *importReadBackAccounts) GetByID(context.Context, int64) (*Account, error) {
	return r.account, r.err
}

type importReceiptStore struct {
	OAuthImportAccountStore
	receipt   OAuthImportReceipt
	confirmed int
}

func (r *importReceiptStore) Receipts(_ context.Context, owner int64, job string) ([]OAuthImportReceipt, error) {
	if owner != r.receipt.OwnerID || job != r.receipt.JobID {
		return nil, nil
	}
	return []OAuthImportReceipt{r.receipt}, nil
}
func (r *importReceiptStore) Confirm(context.Context, OAuthImportReceipt) error {
	r.confirmed++
	r.receipt.CacheSynced = true
	return nil
}

type importInvalidator struct {
	calls int
	err   error
}

func (i *importInvalidator) InvalidateToken(context.Context, *Account) error { i.calls++; return i.err }
func TestOAuthImportReceiptReadBackAndCacheRecovery(t *testing.T) {
	proxy := int64(42)
	a := &Account{ID: 3, Platform: "openai", Type: "oauth", ProxyID: &proxy, GroupIDs: []int64{10}, Credentials: map[string]any{"email": "demo@example.com", "chatgpt_account_id": "workspace-one", "access_token": "synthetic-access", "refresh_token": "synthetic-refresh"}}
	store := &importReceiptStore{receipt: OAuthImportReceipt{OwnerID: 7, JobID: "job", TotalRows: 2, GroupIDs: []int64{10}, TokenFingerprint: OAuthImportTokenFingerprint(a.Credentials), Result: oauthimport.Result{Line: 1, AccountID: 3, Email: "demo@example.com", ProxyID: 42, WorkspaceID: "workspace-one", Action: "updated"}}}
	accounts := &importReadBackAccounts{account: a}
	tokens := &importInvalidator{}
	svc := NewOAuthImportAccountService(store, nil, accounts, tokens, nil)
	recovered, err := svc.Recover(t.Context(), 7, "job")
	require.NoError(t, err)
	require.True(t, recovered.Recovered)
	require.Equal(t, 2, recovered.TotalRows)
	require.Equal(t, "cache_sync_pending", recovered.Rows[0].Reason)
	require.Zero(t, tokens.calls)
	tokens.err = errors.New("cache unavailable")
	reconciled, err := svc.Reconcile(t.Context(), 7, "job")
	require.NoError(t, err)
	require.Equal(t, "unconfirmed", reconciled.Rows[0].State)
	require.Zero(t, store.confirmed)
	tokens.err = nil
	reconciled, err = svc.Reconcile(t.Context(), 7, "job")
	require.NoError(t, err)
	require.Equal(t, "verified", reconciled.Rows[0].Verification)
	require.Equal(t, 1, store.confirmed)
	a.Credentials["refresh_token"] = "later-refresh"
	reconciled, err = svc.Reconcile(t.Context(), 7, "job")
	require.NoError(t, err)
	require.Equal(t, "saved_credentials_changed", reconciled.Rows[0].Reason)
	require.Equal(t, 2, tokens.calls, "later token changes must not trigger another cache write or login")
	_, err = svc.Recover(t.Context(), 8, "job")
	require.ErrorIs(t, err, oauthimport.ErrNotFound)
}
