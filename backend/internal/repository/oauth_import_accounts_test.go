package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestOAuthImportPostgresAtomicSaveAndReconciliation(t *testing.T) {
	dsn := os.Getenv("POOL_TEST_PG")
	if dsn == "" {
		t.Skip("set POOL_TEST_PG to a disposable PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	schema := pq.QuoteIdentifier("oauthimport_" + uuid.NewString()[:8])
	_, err = db.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	scoped, err := sql.Open("postgres", dsn+" search_path="+schema)
	require.NoError(t, err)
	defer scoped.Close()
	_, err = scoped.Exec(`CREATE TABLE users(id bigint PRIMARY KEY);INSERT INTO users VALUES(7),(8);
 CREATE TABLE proxies(id bigint PRIMARY KEY,protocol text,host text,port int,username text,password text,status text,deleted_at timestamptz);INSERT INTO proxies VALUES(42,'http','proxy.example',8080,NULL,NULL,'active',NULL),(43,'http','other.example',8080,NULL,NULL,'active',NULL);
 CREATE TABLE groups(id bigint PRIMARY KEY,deleted_at timestamptz);INSERT INTO groups VALUES(10,NULL),(20,NULL);
 CREATE TABLE accounts(id bigserial PRIMARY KEY,name text,platform text,type text,credentials jsonb,extra jsonb,proxy_id bigint,concurrency int,priority int,load_factor int,status text NOT NULL DEFAULT 'active',error_message text,schedulable boolean,parent_account_id bigint,deleted_at timestamptz,updated_at timestamptz DEFAULT now());
 CREATE TABLE account_groups(account_id bigint,group_id bigint,priority int,PRIMARY KEY(account_id,group_id));
 CREATE TABLE scheduler_outbox(id bigserial PRIMARY KEY,event_type text,account_id bigint,group_id bigint,payload jsonb,created_at timestamptz DEFAULT now(),dedup_key text);CREATE UNIQUE INDEX outbox_dedup ON scheduler_outbox(dedup_key) WHERE dedup_key IS NOT NULL;`)
	require.NoError(t, err)
	migration, err := os.ReadFile("../../migrations/260_oauth_import_receipts.sql")
	require.NoError(t, err)
	_, err = scoped.Exec(string(migration))
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, scoped)))
	store := &oauthImportAccountStore{db: scoped, client: client}
	in := service.OAuthImportSaveInput{OwnerID: 7, JobID: uuid.NewString(), Line: 1, TotalRows: 1, ProxyID: 42, ProxyURL: "http://proxy.example:8080", Mode: "skip", Identity: service.OAuthImportIdentity{Email: "demo@example.com", WorkspaceID: "workspace-one", GroupIDs: []int64{10}}, Credentials: map[string]any{"email": "demo@example.com", "chatgpt_account_id": "workspace-one", "access_token": "synthetic-access", "refresh_token": "synthetic-refresh"}}
	var created, afterCommit atomic.Int32
	creator := func(req service.OAuthImportSaveInput, fail bool) func(context.Context) (*service.Account, error) {
		return func(ctx context.Context) (*service.Account, error) {
			created.Add(1)
			tx := dbent.TxFromContext(ctx)
			if tx == nil {
				return nil, errors.New("missing transaction")
			}
			raw, err := json.Marshal(req.Credentials)
			if err != nil {
				return nil, err
			}
			var id int64
			rows, err := tx.Client().QueryContext(ctx, `INSERT INTO accounts(name,platform,type,credentials,extra,proxy_id,concurrency,priority,load_factor,status,error_message,schedulable) VALUES('original-name','openai','oauth',$1,'{"preserved":true}',42,8,73,4,'error','retained error',false) RETURNING id`, raw)
			if err != nil {
				return nil, err
			}
			if !rows.Next() {
				rows.Close()
				return nil, errors.New("missing account")
			}
			err = rows.Scan(&id)
			rows.Close()
			if err != nil {
				return nil, err
			}
			for _, group := range req.Identity.GroupIDs {
				if _, err = tx.Client().ExecContext(ctx, `INSERT INTO account_groups VALUES($1,$2,19)`, id, group); err != nil {
					return nil, err
				}
			}
			service.AfterAccountCommit(ctx, func(context.Context) { afterCommit.Add(1) })
			if fail {
				return nil, errors.New("simulated creation failure")
			}
			return &service.Account{ID: id}, nil
		}
	}
	receipt, err := store.Save(t.Context(), in, creator(in, true))
	require.Error(t, err)
	var count int
	require.NoError(t, scoped.QueryRow(`SELECT count(*) FROM accounts`).Scan(&count))
	require.Zero(t, count)
	require.Zero(t, afterCommit.Load())
	receipt, err = store.Save(t.Context(), in, creator(in, false))
	require.NoError(t, err)
	require.Equal(t, "created", receipt.Result.Action)
	require.Equal(t, int32(1), afterCommit.Load())
	rows, err := store.Receipts(t.Context(), 7, in.JobID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.False(t, rows[0].CacheSynced)
	require.NoError(t, store.Confirm(t.Context(), receipt))
	rows, err = store.Receipts(t.Context(), 7, in.JobID)
	require.NoError(t, err)
	require.True(t, rows[0].CacheSynced)
	rows, err = store.Receipts(t.Context(), 8, in.JobID)
	require.NoError(t, err)
	require.Empty(t, rows)
	replay, err := store.Save(t.Context(), in, creator(in, false))
	require.NoError(t, err)
	require.Equal(t, receipt.Result.AccountID, replay.Result.AccountID)
	require.Equal(t, int32(2), created.Load())
	wrong := in
	wrong.Identity.Email = "other@example.com"
	_, err = store.Save(t.Context(), wrong, creator(wrong, false))
	require.ErrorIs(t, err, service.ErrOAuthImportChanged)
	readCredentials := func() map[string]any {
		t.Helper()
		var raw []byte
		require.NoError(t, scoped.QueryRow(`SELECT credentials FROM accounts WHERE id=$1`, receipt.Result.AccountID).Scan(&raw))
		var c map[string]any
		require.NoError(t, json.Unmarshal(raw, &c))
		return c
	}
	old := readCredentials()
	old["model_mapping"] = map[string]any{"alias": "actual"}
	raw, _ := json.Marshal(old)
	_, err = scoped.Exec(`UPDATE accounts SET credentials=$2 WHERE id=$1`, receipt.Result.AccountID, raw)
	require.NoError(t, err)
	update := in
	update.JobID = uuid.NewString()
	update.Mode = "update"
	update.ExpectedAccountID = receipt.Result.AccountID
	update.ExpectedCredentials = service.OAuthCredentialsFingerprint(old)
	update.Credentials = map[string]any{"email": "demo@example.com", "chatgpt_account_id": "workspace-one", "access_token": "new-access", "refresh_token": "new-refresh"}
	updated, err := store.Save(t.Context(), update, creator(update, false))
	require.NoError(t, err)
	require.Equal(t, "updated", updated.Result.Action)
	current := readCredentials()
	require.Equal(t, "new-refresh", current["refresh_token"])
	require.Equal(t, map[string]any{"alias": "actual"}, current["model_mapping"])
	var name, status, errorMessage string
	var proxyID, concurrency, priority, factor, groupPriority int
	var schedulable bool
	require.NoError(t, scoped.QueryRow(`SELECT name,status,error_message,proxy_id,concurrency,priority,load_factor,schedulable FROM accounts WHERE id=$1`, receipt.Result.AccountID).Scan(&name, &status, &errorMessage, &proxyID, &concurrency, &priority, &factor, &schedulable))
	require.Equal(t, "original-name", name)
	require.Equal(t, "error", status)
	require.Equal(t, "retained error", errorMessage)
	require.Equal(t, 42, proxyID)
	require.Equal(t, 8, concurrency)
	require.Equal(t, 73, priority)
	require.Equal(t, 4, factor)
	require.False(t, schedulable)
	require.NoError(t, scoped.QueryRow(`SELECT priority FROM account_groups WHERE account_id=$1`, receipt.Result.AccountID).Scan(&groupPriority))
	require.Equal(t, 19, groupPriority)
	stale := update
	stale.JobID = uuid.NewString()
	_, err = store.Save(t.Context(), stale, creator(stale, false))
	require.ErrorIs(t, err, service.ErrOAuthImportChanged)
	mismatch := update
	mismatch.JobID = uuid.NewString()
	mismatch.ExpectedCredentials = service.OAuthCredentialsFingerprint(current)
	mismatch.ProxyID = 43
	mismatch.ProxyURL = "http://other.example:8080"
	_, err = store.Save(t.Context(), mismatch, creator(mismatch, false))
	require.ErrorIs(t, err, service.ErrOAuthImportProxyMismatch)
	// Updating valid credentials clears only a recognized stale authentication
	// error, without enabling scheduling or triggering another automatic login.
	_, err = scoped.Exec(`UPDATE accounts SET status='error',error_message='Token refresh failed (non-retryable): invalid_grant' WHERE id=$1`, receipt.Result.AccountID)
	require.NoError(t, err)
	authUpdate := update
	authUpdate.JobID = uuid.NewString()
	authUpdate.ExpectedCredentials = service.OAuthCredentialsFingerprint(readCredentials())
	_, err = store.Save(t.Context(), authUpdate, creator(authUpdate, false))
	require.NoError(t, err)
	require.NoError(t, scoped.QueryRow(`SELECT status,error_message,schedulable FROM accounts WHERE id=$1`, receipt.Result.AccountID).Scan(&status, &errorMessage, &schedulable))
	require.Equal(t, "active", status)
	require.Empty(t, errorMessage)
	require.False(t, schedulable)
	// Other workspaces and disjoint group scopes can coexist for the same email.
	other := in
	other.JobID = uuid.NewString()
	other.Identity.WorkspaceID = "workspace-two"
	other.Credentials = map[string]any{"email": "demo@example.com", "chatgpt_account_id": "workspace-two", "access_token": "other-access", "refresh_token": "other-refresh"}
	otherReceipt, err := store.Save(t.Context(), other, creator(other, false))
	require.NoError(t, err)
	require.NotEqual(t, receipt.Result.AccountID, otherReceipt.Result.AccountID)
	disjoint := in
	disjoint.JobID = uuid.NewString()
	disjoint.Identity.GroupIDs = []int64{20}
	disjointReceipt, err := store.Save(t.Context(), disjoint, creator(disjoint, false))
	require.NoError(t, err)
	require.NotEqual(t, receipt.Result.AccountID, disjointReceipt.Result.AccountID)
	// Cross-instance equivalent requests create exactly one account.
	concurrent := other
	concurrent.Identity.WorkspaceID = "workspace-concurrent"
	concurrent.Credentials = map[string]any{"email": "demo@example.com", "chatgpt_account_id": "workspace-concurrent", "access_token": "concurrent-access", "refresh_token": "concurrent-refresh"}
	before := created.Load()
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for range 6 {
		wg.Go(func() {
			req := concurrent
			req.JobID = uuid.NewString()
			_, e := store.Save(t.Context(), req, creator(req, false))
			errs <- e
		})
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		require.NoError(t, e)
	}
	require.Equal(t, before+1, created.Load())
	// A duplicate identity created outside this importer is never updated by guess.
	_, err = scoped.Exec(`INSERT INTO accounts(name,platform,type,credentials,proxy_id) SELECT name,platform,type,credentials,proxy_id FROM accounts WHERE id=$1`, receipt.Result.AccountID)
	require.NoError(t, err)
	_, err = scoped.Exec(`INSERT INTO account_groups SELECT max(id),10,1 FROM accounts`)
	require.NoError(t, err)
	ambiguous := in
	ambiguous.JobID = uuid.NewString()
	_, err = store.Save(t.Context(), ambiguous, creator(ambiguous, false))
	require.ErrorIs(t, err, service.ErrOAuthImportAmbiguous)
}
