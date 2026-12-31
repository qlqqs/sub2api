package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/oauthimport"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type oauthImportAccountStore struct {
	db     *sql.DB
	client *dbent.Client
}

func NewOAuthImportAccountStore(db *sql.DB, client *dbent.Client) service.OAuthImportAccountStore {
	return &oauthImportAccountStore{db, client}
}

const oauthReceiptFields = `owner_id,job_id::text,line,total_rows,COALESCE(account_id,0),email,workspace_id,workspace_kind,proxy_id,group_ids,action,token_fingerprint,cache_synced`

func scanOAuthImportReceipt(row interface{ Scan(...any) error }) (service.OAuthImportReceipt, error) {
	var r service.OAuthImportReceipt
	var groups []byte
	err := row.Scan(&r.OwnerID, &r.JobID, &r.Result.Line, &r.TotalRows, &r.Result.AccountID, &r.Result.Email, &r.Result.WorkspaceID, &r.Result.WorkspaceKind, &r.Result.ProxyID, &groups, &r.Result.Action, &r.TokenFingerprint, &r.CacheSynced)
	if err != nil {
		return r, err
	}
	err = json.Unmarshal(groups, &r.GroupIDs)
	return r, err
}
func (r *oauthImportAccountStore) Receipts(ctx context.Context, owner int64, job string) ([]service.OAuthImportReceipt, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+oauthReceiptFields+` FROM oauth_import_receipts WHERE owner_id=$1 AND job_id=$2 ORDER BY line`, owner, job)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []service.OAuthImportReceipt{}
	for rows.Next() {
		receipt, e := scanOAuthImportReceipt(rows)
		if e != nil {
			return nil, e
		}
		result = append(result, receipt)
	}
	return result, rows.Err()
}
func (r *oauthImportAccountStore) Save(ctx context.Context, in service.OAuthImportSaveInput, create func(context.Context) (*service.Account, error)) (service.OAuthImportReceipt, error) {
	var receipt service.OAuthImportReceipt
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return receipt, err
	}
	defer tx.Rollback()
	client := tx.Client()
	txCtx := dbent.NewTxContext(ctx, tx)
	// All native import jobs for an email serialize across instances and groups.
	if _, err = client.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('oauth_import:'||lower($1),0))`, in.Identity.Email); err != nil {
		return receipt, err
	}
	row, err := client.QueryContext(ctx, `SELECT `+oauthReceiptFields+` FROM oauth_import_receipts WHERE owner_id=$1 AND job_id=$2 AND line=$3`, in.OwnerID, in.JobID, in.Line)
	if err != nil {
		return receipt, err
	}
	if row.Next() {
		receipt, err = scanOAuthImportReceipt(row)
		row.Close()
		if err != nil {
			return receipt, err
		}
		wanted := append([]int64{}, in.Identity.GroupIDs...)
		sort.Slice(wanted, func(i, j int) bool { return wanted[i] < wanted[j] })
		if !strings.EqualFold(receipt.Result.Email, in.Identity.Email) || receipt.Result.WorkspaceID != in.Identity.WorkspaceID || receipt.Result.ProxyID != in.ProxyID || !slices.Equal(receipt.GroupIDs, wanted) {
			return receipt, service.ErrOAuthImportChanged
		}
		return receipt, tx.Commit()
	}
	err = row.Err()
	row.Close()
	if err != nil {
		return receipt, err
	}
	groups := append([]int64{}, in.Identity.GroupIDs...)
	sort.Slice(groups, func(i, j int) bool { return groups[i] < groups[j] })
	if err = lockLiveGroups(ctx, client, groups); err != nil {
		return receipt, err
	}
	// Bind the whole grant to the original proxy snapshot, including credentials.
	var proxy service.Proxy
	proxies, err := client.QueryContext(ctx, `SELECT id,protocol,host,port,COALESCE(username,''),COALESCE(password,''),status FROM proxies WHERE id=$1 AND deleted_at IS NULL FOR SHARE`, in.ProxyID)
	if err != nil {
		return receipt, err
	}
	if !proxies.Next() {
		proxies.Close()
		return receipt, service.ErrOAuthImportProxyMismatch
	}
	err = proxies.Scan(&proxy.ID, &proxy.Protocol, &proxy.Host, &proxy.Port, &proxy.Username, &proxy.Password, &proxy.Status)
	proxies.Close()
	if err != nil {
		return receipt, err
	}
	if proxy.Status != "active" || proxy.URL() != in.ProxyURL {
		return receipt, service.ErrOAuthImportProxyMismatch
	}
	matches, err := client.QueryContext(ctx, `SELECT a.id,a.credentials,a.proxy_id,a.status,COALESCE(a.error_message,'') FROM accounts a WHERE a.deleted_at IS NULL AND a.platform='openai' AND a.type='oauth' AND a.parent_account_id IS NULL AND lower(a.credentials->>'email')=lower($1) AND COALESCE(NULLIF(a.credentials->>'chatgpt_account_id',''),a.credentials->>'account_id','')=$2 AND ((cardinality($3::bigint[])=0 AND NOT EXISTS(SELECT 1 FROM account_groups ag WHERE ag.account_id=a.id)) OR EXISTS(SELECT 1 FROM account_groups ag WHERE ag.account_id=a.id AND ag.group_id=ANY($3::bigint[]))) ORDER BY a.id FOR UPDATE OF a`, in.Identity.Email, in.Identity.WorkspaceID, pq.Array(groups))
	if err != nil {
		return receipt, err
	}
	type match struct {
		id           int64
		credentials  map[string]any
		proxyID      sql.NullInt64
		status       string
		errorMessage string
	}
	found := []match{}
	for matches.Next() {
		var a match
		var raw []byte
		if err = matches.Scan(&a.id, &raw, &a.proxyID, &a.status, &a.errorMessage); err != nil {
			break
		}
		if err = json.Unmarshal(raw, &a.credentials); err != nil {
			break
		}
		found = append(found, a)
	}
	if err == nil {
		err = matches.Err()
	}
	matches.Close()
	if err != nil {
		return receipt, err
	}
	if len(found) > 1 {
		return receipt, service.ErrOAuthImportAmbiguous
	}
	action := "created"
	var accountID int64
	if len(found) == 1 {
		a := found[0]
		accountID = a.id
		if in.Mode != "update" {
			action = "skipped"
		} else {
			currentMode := &service.Account{Platform: "openai", Type: "oauth", Credentials: a.credentials}
			if currentMode.IsOpenAIPersonalAccessToken() || currentMode.IsOpenAIAgentIdentity() {
				return receipt, service.ErrOAuthImportChanged
			}
			if in.ExpectedAccountID != a.id || in.ExpectedCredentials == "" || service.OAuthCredentialsFingerprint(a.credentials) != in.ExpectedCredentials {
				return receipt, service.ErrOAuthImportChanged
			}
			if !a.proxyID.Valid || a.proxyID.Int64 != in.ProxyID {
				return receipt, service.ErrOAuthImportProxyMismatch
			}
			clearAuthError := service.NeedsAutoRelogin(&service.Account{Platform: "openai", Type: "oauth", Status: a.status, ErrorMessage: a.errorMessage, Credentials: a.credentials})
			for key, value := range in.Credentials {
				a.credentials[key] = value
			}
			a.credentials = service.SanitizeStoredCredentials(service.PlatformOpenAI, a.credentials)
			version := time.Now().UnixMilli()
			if old := credentialVersion(a.credentials); version <= old {
				version = old + 1
			}
			a.credentials["_token_version"] = version
			next, err := json.Marshal(a.credentials)
			if err != nil {
				return receipt, err
			}
			if _, err = client.ExecContext(ctx, `UPDATE accounts SET credentials=$2::jsonb,status=CASE WHEN $3 THEN 'active' ELSE status END,error_message=CASE WHEN $3 THEN '' ELSE error_message END,updated_at=NOW() WHERE id=$1`, accountID, next, clearAuthError); err != nil {
				return receipt, err
			}
			if err = enqueueSchedulerOutbox(ctx, client, service.SchedulerOutboxEventAccountChanged, &accountID, nil, nil); err != nil {
				return receipt, err
			}
			action = "updated"
		}
	} else {
		if in.ExpectedAccountID > 0 {
			return receipt, service.ErrOAuthImportChanged
		}
		account, err := create(txCtx)
		if err != nil {
			return receipt, err
		}
		if account == nil || account.ID <= 0 {
			return receipt, errors.New("account creation returned no ID")
		}
		accountID = account.ID
	}
	groupJSON, err := json.Marshal(groups)
	if err != nil {
		return receipt, err
	}
	fingerprint := service.OAuthImportTokenFingerprint(in.Credentials)
	if action == "skipped" {
		fingerprint = service.OAuthImportTokenFingerprint(found[0].credentials)
	}
	_, err = client.ExecContext(ctx, `INSERT INTO oauth_import_receipts(owner_id,job_id,line,total_rows,account_id,email,workspace_id,workspace_kind,proxy_id,group_ids,action,token_fingerprint) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, in.OwnerID, in.JobID, in.Line, in.TotalRows, accountID, strings.ToLower(in.Identity.Email), in.Identity.WorkspaceID, in.WorkspaceKind, in.ProxyID, groupJSON, action, fingerprint)
	if err != nil {
		return receipt, err
	}
	receipt = service.OAuthImportReceipt{OwnerID: in.OwnerID, JobID: in.JobID, TotalRows: in.TotalRows, GroupIDs: groups, TokenFingerprint: fingerprint, Result: oauthimport.Result{Line: in.Line, Email: in.Identity.Email, AccountID: accountID, ProxyID: in.ProxyID, WorkspaceID: in.Identity.WorkspaceID, WorkspaceKind: in.WorkspaceKind, Action: action}}
	return receipt, tx.Commit()
}
func credentialVersion(values map[string]any) int64 {
	a := &service.Account{Credentials: values}
	return a.GetCredentialAsInt64("_token_version")
}

func (r *oauthImportAccountStore) Confirm(ctx context.Context, receipt service.OAuthImportReceipt) error {
	result, err := r.db.ExecContext(ctx, `UPDATE oauth_import_receipts SET cache_synced=TRUE WHERE owner_id=$1 AND job_id=$2 AND line=$3 AND account_id=$4 AND token_fingerprint=$5`, receipt.OwnerID, receipt.JobID, receipt.Result.Line, receipt.Result.AccountID, receipt.TokenFingerprint)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return service.ErrOAuthImportChanged
	}
	return err
}
