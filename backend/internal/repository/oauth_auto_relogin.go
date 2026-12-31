package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/oauthimport"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

type autoReloginStore struct{ db *sql.DB }

func NewAutoReloginStore(db *sql.DB) service.AutoReloginStore { return &autoReloginStore{db} }

const autoReloginFields = `account_id,enabled,encrypted_login,COALESCE(proxy_id,0),revision,state,reason,source_error,committed_version,last_attempt,last_success,restore_schedulable,proxy_fingerprint,stage,progress,http_status,retry_count,next_retry_at,attempt_fingerprint`

func scanAutoRelogin(row interface{ Scan(...any) error }) (service.AutoReloginConfig, error) {
	var c service.AutoReloginConfig
	var progress []byte
	err := row.Scan(&c.AccountID, &c.Enabled, &c.Encrypted, &c.ProxyID, &c.Revision, &c.State, &c.Reason, &c.SourceError, &c.CommittedVersion, &c.LastAttempt, &c.LastSuccess, &c.RestoreSchedulable, &c.ProxyFingerprint, &c.Stage, &progress, &c.HTTPStatus, &c.RetryCount, &c.NextRetryAt, &c.AttemptFingerprint)
	if err == nil {
		err = json.Unmarshal(progress, &c.Progress)
	}
	c.HasCredentials = c.Encrypted != ""
	return c, err
}
func (r *autoReloginStore) Get(ctx context.Context, id int64) (service.AutoReloginConfig, error) {
	c, err := scanAutoRelogin(r.db.QueryRowContext(ctx, `SELECT `+autoReloginFields+` FROM oauth_auto_relogin WHERE account_id=$1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return service.AutoReloginConfig{AccountID: id, State: "disabled"}, nil
	}
	return c, err
}
func (r *autoReloginStore) Save(ctx context.Context, a *service.Account, enabled bool, encrypted string) (service.AutoReloginConfig, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return service.AutoReloginConfig{}, err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM accounts WHERE id=$1 AND deleted_at IS NULL AND platform='openai' AND type='oauth' AND proxy_id IS NOT DISTINCT FROM $2 AND credentials->>'email' IS NOT DISTINCT FROM $3 FOR UPDATE`, a.ID, a.ProxyID, a.GetCredential("email")).Scan(&id)
	if err != nil {
		return service.AutoReloginConfig{}, err
	}
	state := "ready"
	var proxy any = a.ProxyID
	if !enabled {
		state = "disabled"
		encrypted = ""
		proxy = nil
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO oauth_auto_relogin(account_id,enabled,encrypted_login,proxy_id,state,restore_schedulable) VALUES($1,$2,$3,$4,$5,$6)
 ON CONFLICT(account_id) DO UPDATE SET enabled=excluded.enabled,encrypted_login=excluded.encrypted_login,proxy_id=excluded.proxy_id,state=excluded.state,revision=oauth_auto_relogin.revision+1,reason='',source_error='',committed_version=0,lease_until=NULL,proxy_fingerprint='',stage='',progress='[]',http_status=0,retry_count=0,next_retry_at=NULL,attempt_fingerprint=''`, a.ID, enabled, encrypted, proxy, state, a.Schedulable)
	if err != nil {
		return service.AutoReloginConfig{}, err
	}
	c, err := scanAutoRelogin(tx.QueryRowContext(ctx, `SELECT `+autoReloginFields+` FROM oauth_auto_relogin WHERE account_id=$1`, a.ID))
	if err != nil {
		return c, err
	}
	return c, tx.Commit()
}
func (r *autoReloginStore) Candidates(ctx context.Context, after int64, retriesOnly bool) ([]int64, error) {
	// A worker that died mid-login must not cause repeated password attempts.
	if _, err := r.db.ExecContext(ctx, `UPDATE oauth_auto_relogin SET state='blocked',reason='interrupted',revision=revision+1,lease_until=NULL,next_retry_at=NULL WHERE enabled AND state='running' AND lease_until<now()`); err != nil {
		return nil, err
	}
	// A delayed retry belongs to its original credential/error snapshot. An
	// operator's replacement or recovery must never be undone by the old plan.
	if _, err := r.db.ExecContext(ctx, `UPDATE oauth_auto_relogin c SET state='blocked',reason='configuration_changed',next_retry_at=NULL,revision=revision+1
 WHERE c.enabled AND (c.state='retry_wait' OR (c.state='ready' AND c.retry_count>0)) AND NOT EXISTS(
 SELECT 1 FROM accounts a WHERE a.id=c.account_id AND a.deleted_at IS NULL AND a.status='error' AND a.platform='openai' AND a.type='oauth' AND a.parent_account_id IS NULL
 AND a.error_message=c.source_error AND a.proxy_id=c.proxy_id AND md5(a.credentials::text)=c.attempt_fingerprint)`); err != nil {
		return nil, err
	}
	rows, err := r.db.QueryContext(ctx, `SELECT c.account_id FROM oauth_auto_relogin c JOIN accounts a ON a.id=c.account_id WHERE (SELECT auto_relogin_enabled FROM pool_settings WHERE id) AND c.enabled AND ((NOT $2::boolean AND c.state IN ('ready','succeeded','syncing')) OR (c.state='retry_wait' AND c.next_retry_at<=now())) AND a.deleted_at IS NULL AND a.status='error' AND a.platform='openai' AND a.type='oauth' AND c.account_id>$1 ORDER BY c.account_id LIMIT 100`, after, retriesOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
func (r *autoReloginStore) Claim(ctx context.Context, c service.AutoReloginConfig, a *service.Account) (service.AutoReloginConfig, bool, error) {
	raw, err := json.Marshal(a.Credentials)
	if err != nil {
		return c, false, err
	}
	c, err = scanAutoRelogin(r.db.QueryRowContext(ctx, `UPDATE oauth_auto_relogin c SET state='running',reason='',stage='',progress='[]',http_status=0,proxy_fingerprint=CASE WHEN (state='ready' AND retry_count=0) OR state='succeeded' THEN '' ELSE proxy_fingerprint END,attempt_fingerprint=CASE WHEN (state='ready' AND retry_count=0) OR state='succeeded' THEN md5(($3::jsonb)::text) ELSE attempt_fingerprint END,retry_count=CASE WHEN state='retry_wait' THEN retry_count+1 WHEN state='succeeded' THEN 0 ELSE retry_count END,next_retry_at=NULL,revision=revision+1,last_attempt=now(),lease_until=now()+interval '10 minutes',source_error=$4
 WHERE account_id=$1 AND revision=$2 AND enabled AND (SELECT auto_relogin_enabled FROM pool_settings WHERE id FOR SHARE) AND (state IN ('ready','succeeded') OR (state='retry_wait' AND next_retry_at<=now() AND retry_count<$6))
 AND ((state='ready' AND retry_count=0) OR state='succeeded' OR (attempt_fingerprint=md5(($3::jsonb)::text) AND source_error=$4 AND proxy_id IS NOT DISTINCT FROM $5))
 AND EXISTS(SELECT 1 FROM accounts a WHERE a.id=c.account_id AND a.deleted_at IS NULL AND a.status='error' AND a.error_message=$4 AND a.credentials=$3::jsonb AND a.proxy_id IS NOT DISTINCT FROM $5)
 RETURNING `+autoReloginFields, a.ID, c.Revision, string(raw), a.ErrorMessage, a.ProxyID, service.AutoReloginMaxRetries))
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	return c, err == nil, err
}
func (r *autoReloginStore) Valid(ctx context.Context, c service.AutoReloginConfig, a *service.Account) (bool, error) {
	raw, err := json.Marshal(a.Credentials)
	if err != nil {
		return false, err
	}
	var ok bool
	err = r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM oauth_auto_relogin c JOIN accounts a ON a.id=c.account_id WHERE c.account_id=$1 AND c.revision=$2 AND c.enabled AND (SELECT auto_relogin_enabled FROM pool_settings WHERE id) AND c.state='running' AND c.lease_until>now() AND a.deleted_at IS NULL AND a.status='error' AND a.error_message=$4 AND a.credentials=$3::jsonb AND a.proxy_id IS NOT DISTINCT FROM $5)`, a.ID, c.Revision, string(raw), a.ErrorMessage, a.ProxyID).Scan(&ok)
	return ok, err
}
func (r *autoReloginStore) Finish(ctx context.Context, c service.AutoReloginConfig, reason string, httpStatus int) error {
	switch reason {
	case "workspace_unconfirmed", "proxy_connection_failed", "auth_navigation_timeout", "auth_navigation_failed", "browser_launch_failed", "auth_page_stalled", "captcha_required", "federated_login", "unsupported_verification", "callback_not_received", "worker_protocol_error", "mail_poll_unavailable", "auth_http_error", "workspace_required", "workspace_not_found", "workspace_invalid", "manual_required", "login_rejected", "mail_timeout", "mail_unavailable", "mailbox_url_missing", "timeout", "browser_failed", "proxy_changed", "proxy_unavailable", "configuration_changed", "credentials_missing", "authorization_failed", "token_exchange_failed", "account_mismatch", "interrupted":
	default:
		reason = "browser_failed"
	}
	delay := service.AutoReloginRetryDelay(reason, httpStatus, c.RetryCount)
	_, err := r.db.ExecContext(ctx, `UPDATE oauth_auto_relogin SET
 state=CASE WHEN state='running' AND $5::bigint>0 AND retry_count<$6 AND (SELECT auto_relogin_enabled FROM pool_settings WHERE id) THEN 'retry_wait' ELSE 'blocked' END,
 next_retry_at=CASE WHEN state='running' AND $5::bigint>0 AND retry_count<$6 AND (SELECT auto_relogin_enabled FROM pool_settings WHERE id) THEN now()+$5*interval '1 second' ELSE NULL END,
 reason=$3,http_status=$4,lease_until=NULL WHERE account_id=$1 AND revision=$2 AND enabled AND state IN ('running','syncing')`, c.AccountID, c.Revision, reason, httpStatus, int64(delay.Seconds()), service.AutoReloginMaxRetries)
	return err
}
func (r *autoReloginStore) Stage(ctx context.Context, c service.AutoReloginConfig, a *service.Account, credentials map[string]any) (bool, error) {
	old, err := json.Marshal(a.Credentials)
	if err != nil {
		return false, err
	}
	next, err := json.Marshal(credentials)
	if err != nil {
		return false, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if ok, err := reloginProxyValid(ctx, tx, c, true); err != nil || !ok {
		return false, err
	}
	var id int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM accounts WHERE id=$1 AND deleted_at IS NULL AND status='error' AND error_message=$4 AND credentials=$2::jsonb AND proxy_id IS NOT DISTINCT FROM $3 FOR UPDATE`, a.ID, string(old), a.ProxyID, a.ErrorMessage).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	err = tx.QueryRowContext(ctx, `UPDATE oauth_auto_relogin SET state='syncing',reason='',committed_version=$3,lease_until=NULL WHERE account_id=$1 AND revision=$2 AND enabled AND (SELECT auto_relogin_enabled FROM pool_settings WHERE id FOR SHARE) AND state='running' AND lease_until>now() RETURNING account_id`, a.ID, c.Revision, credentials["_token_version"]).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE accounts SET credentials=$2::jsonb,updated_at=now() WHERE id=$1`, a.ID, string(next))
	if err != nil {
		return false, err
	}
	if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &a.ID, nil, nil); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
func (r *autoReloginStore) Activate(ctx context.Context, c service.AutoReloginConfig, a *service.Account) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if ok, err := reloginProxyValid(ctx, tx, c, true); err != nil || !ok {
		return false, err
	}
	var id int64
	raw, err := json.Marshal(a.Credentials)
	if err != nil {
		return false, err
	}
	err = tx.QueryRowContext(ctx, `SELECT id FROM accounts WHERE id=$1 AND deleted_at IS NULL AND status='error' AND error_message=$2 AND credentials=$3::jsonb AND proxy_id=$4 FOR UPDATE`, a.ID, c.SourceError, string(raw), c.ProxyID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	err = tx.QueryRowContext(ctx, `UPDATE oauth_auto_relogin SET state='succeeded',reason='',last_success=now(),next_retry_at=NULL WHERE account_id=$1 AND revision=$2 AND enabled AND (SELECT auto_relogin_enabled FROM pool_settings WHERE id FOR SHARE) AND state='syncing' AND committed_version=$3 RETURNING account_id`, a.ID, c.Revision, a.GetCredentialAsInt64("_token_version")).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE accounts SET status='active',error_message='',schedulable=(SELECT restore_schedulable FROM oauth_auto_relogin WHERE account_id=$1) AND NOT EXISTS (SELECT 1 FROM scheduling_control_accounts s JOIN sub2api_plugin_installations p ON p.id=s.plugin_id WHERE s.account_id=$1 AND NOT s.group_scoped AND p.state='enabled' AND s.applied->>'schedulable'='false'),temp_unschedulable_until=CASE WHEN $2 AND (lower(coalesce(temp_unschedulable_reason,'')) LIKE 'oauth 401%' OR lower(coalesce(temp_unschedulable_reason,'')) LIKE 'authentication failed (401)%') THEN NULL ELSE temp_unschedulable_until END,temp_unschedulable_reason=CASE WHEN $2 AND (lower(coalesce(temp_unschedulable_reason,'')) LIKE 'oauth 401%' OR lower(coalesce(temp_unschedulable_reason,'')) LIKE 'authentication failed (401)%') THEN NULL ELSE temp_unschedulable_reason END,updated_at=now() WHERE id=$1`, a.ID, service.AutoReloginClearsTemp(a))
	if err != nil {
		return false, err
	}
	if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &a.ID, nil, nil); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// Store only a one-way fingerprint. Include authentication and endpoint fields,
// and lock the proxy through Stage/Activate so edits cannot race activation.
const reloginProxyIdentity = `jsonb_build_array(protocol,host,port,COALESCE(username,''),COALESCE(password,''))`

func (r *autoReloginStore) BindProxy(ctx context.Context, c service.AutoReloginConfig, p *service.Proxy) (service.AutoReloginConfig, bool, error) {
	raw, err := json.Marshal([]any{p.Protocol, p.Host, p.Port, p.Username, p.Password})
	if err != nil {
		return c, false, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return c, false, err
	}
	defer tx.Rollback()
	var fingerprint string
	err = tx.QueryRowContext(ctx, `SELECT md5((`+reloginProxyIdentity+`)::text) FROM proxies WHERE id=$1 AND deleted_at IS NULL AND status='active' AND `+reloginProxyIdentity+`=$2::jsonb FOR SHARE`, c.ProxyID, string(raw)).Scan(&fingerprint)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	if c.ProxyFingerprint != "" && c.ProxyFingerprint != fingerprint {
		return c, false, nil
	}
	result, err := tx.ExecContext(ctx, `UPDATE oauth_auto_relogin SET proxy_fingerprint=$3 WHERE account_id=$1 AND revision=$2 AND enabled AND state='running'`, c.AccountID, c.Revision, fingerprint)
	if err != nil {
		return c, false, err
	}
	rows, err := result.RowsAffected()
	if err != nil || rows != 1 {
		return c, false, err
	}
	c.ProxyFingerprint = fingerprint
	return c, true, tx.Commit()
}
func reloginProxyValid(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, c service.AutoReloginConfig, lock bool) (bool, error) {
	query := `SELECT id FROM proxies WHERE id=$1 AND deleted_at IS NULL AND status='active' AND protocol IN ('http','https') AND md5((` + reloginProxyIdentity + `)::text)=$2`
	if lock {
		query += ` FOR SHARE`
	}
	var id int64
	err := db.QueryRowContext(ctx, query, c.ProxyID, c.ProxyFingerprint).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}
func (r *autoReloginStore) ProxyValid(ctx context.Context, c service.AutoReloginConfig) (bool, error) {
	return reloginProxyValid(ctx, r.db, c, false)
}
func (r *autoReloginStore) Progress(ctx context.Context, c service.AutoReloginConfig, stage string) error {
	if !oauthimport.ValidProgressStage(stage) {
		return nil
	}
	_, err := r.db.ExecContext(ctx, `UPDATE oauth_auto_relogin SET stage=$3,progress=progress||jsonb_build_array(jsonb_build_object('stage',$3::text,'at',now())) WHERE account_id=$1 AND revision=$2 AND enabled AND state='running' AND stage<>$3 AND jsonb_array_length(progress)<64`, c.AccountID, c.Revision, stage)
	return err
}
