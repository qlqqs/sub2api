package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"github.com/Wei-Shaw/sub2api/internal/oauthimport"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func reloginReviewDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("POOL_TEST_PG")
	if dsn == "" {
		t.Skip("set POOL_TEST_PG to a disposable test database")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	schema := pq.QuoteIdentifier("relogin_" + uuid.NewString()[:8])
	_, err = db.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	t.Cleanup(func() { db.Exec("DROP SCHEMA " + schema + " CASCADE") })
	scoped, err := sql.Open("postgres", dsn+" search_path="+schema)
	require.NoError(t, err)
	t.Cleanup(func() { scoped.Close() })
	_, err = scoped.Exec(`CREATE TABLE proxies(id bigint PRIMARY KEY,protocol text,host text,port integer,username text,password text,status text,deleted_at timestamptz); INSERT INTO proxies VALUES(42,'http','proxy.example',8080,'','','active',NULL);
 CREATE TABLE accounts(id bigint PRIMARY KEY,platform text,type text,status text,credentials jsonb,proxy_id bigint,error_message text,schedulable boolean,deleted_at timestamptz,updated_at timestamptz,parent_account_id bigint,extra jsonb,temp_unschedulable_until timestamptz,temp_unschedulable_reason text);
 CREATE TABLE sub2api_plugin_installations(id bigint PRIMARY KEY,state text);
 CREATE TABLE scheduling_control_accounts(account_id bigint PRIMARY KEY,plugin_id bigint,group_scoped boolean DEFAULT false,original jsonb,applied jsonb,generation bigint,probe_until timestamptz,updated_at timestamptz);
 CREATE SEQUENCE scheduling_control_generation_seq;
 CREATE TABLE scheduler_outbox(id bigserial PRIMARY KEY,event_type text,account_id bigint,group_id bigint,payload jsonb,created_at timestamptz DEFAULT now(),dedup_key text);
 CREATE UNIQUE INDEX outbox_dedup ON scheduler_outbox(dedup_key) WHERE dedup_key IS NOT NULL;`)
	require.NoError(t, err)
	migration, err := os.ReadFile("../../migrations/256_oauth_auto_relogin.sql")
	require.NoError(t, err)
	_, err = scoped.Exec(string(migration))
	require.NoError(t, err)
	migration, err = os.ReadFile("../../migrations/258_pool_math.sql")
	require.NoError(t, err)
	_, err = scoped.Exec(string(migration))
	require.NoError(t, err)
	migration, err = os.ReadFile("../../migrations/262_pool_math_model.sql")
	require.NoError(t, err)
	_, err = scoped.Exec(string(migration))
	require.NoError(t, err)
	_, err = scoped.Exec("UPDATE pool_settings SET auto_relogin_enabled=true")
	require.NoError(t, err)
	migration, err = os.ReadFile("../../migrations/263_oauth_relogin_recovery.sql")
	require.NoError(t, err)
	_, err = scoped.Exec(string(migration))
	require.NoError(t, err)

	migration, err = os.ReadFile("../../migrations/265_native_scheduling_recovery.sql")
	require.NoError(t, err)
	_, err = scoped.Exec(string(migration))
	require.NoError(t, err)
	migration, err = os.ReadFile("../../migrations/266_oauth_relogin_retries.sql")
	require.NoError(t, err)
	_, err = scoped.Exec(string(migration))
	require.NoError(t, err)

	return scoped
}
func TestAutoReloginSchedulingIntent(t *testing.T) {
	for _, mode := range []string{"resume", "manual_pause", "bulk_pause", "paused_before_error", "repeated_error", "plugin_pause"} {
		t.Run(mode, func(t *testing.T) {
			db := reloginReviewDB(t)
			s := &autoReloginStore{db: db}
			proxy := int64(42)
			a := &service.Account{ID: 1, Platform: "openai", Type: "oauth", Status: "active", Schedulable: mode != "paused_before_error", ProxyID: &proxy, Credentials: map[string]any{"email": "demo@example.com", "chatgpt_account_id": "team-1", "_token_version": 1}, ErrorMessage: "Token refresh failed (non-retryable): invalid_grant"}
			raw, _ := json.Marshal(a.Credentials)
			_, err := db.Exec(`INSERT INTO accounts(id,platform,type,status,credentials,proxy_id,error_message,schedulable) VALUES(1,'openai','oauth','active',$1,42,'',$2)`, string(raw), a.Schedulable)
			require.NoError(t, err)
			_, err = s.Save(t.Context(), a, true, "synthetic")
			require.NoError(t, err)
			if mode == "plugin_pause" {
				_, err = db.Exec(`INSERT INTO sub2api_plugin_installations VALUES(3,'enabled');
 INSERT INTO scheduling_control_accounts(account_id,plugin_id,original,applied) VALUES(1,3,'{"schedulable":true}','{"schedulable":false}');
 UPDATE accounts SET schedulable=false WHERE id=1;`)
				require.NoError(t, err)
			}
			_, err = db.Exec(`UPDATE accounts SET status='error',error_message=$1,schedulable=false WHERE id=1`, a.ErrorMessage)
			require.NoError(t, err)
			if mode == "repeated_error" {
				_, err = db.Exec(`UPDATE accounts SET status='error',schedulable=false WHERE id=1`)
				require.NoError(t, err)
			}
			a.Status = "error"
			a.Schedulable = false
			cfg, err := s.Get(t.Context(), 1)
			require.NoError(t, err)
			if mode == "plugin_pause" {
				require.True(t, cfg.RestoreSchedulable, "auth failure preserves the administrator baseline")
			}

			claim, ok, err := s.Claim(t.Context(), cfg, a)
			require.NoError(t, err)
			require.True(t, ok)
			claim, ok, err = s.BindProxy(t.Context(), claim, &service.Proxy{ID: 42, Protocol: "http", Host: "proxy.example", Port: 8080})
			require.NoError(t, err)
			require.True(t, ok)
			next := map[string]any{"email": "demo@example.com", "chatgpt_account_id": "team-1", "_token_version": 2}
			ok, err = s.Stage(t.Context(), claim, a, next)
			require.NoError(t, err)
			require.True(t, ok)
			accounts := &accountRepository{sql: db}
			if mode == "manual_pause" {
				require.NoError(t, accounts.SetSchedulable(t.Context(), 1, false))
			}
			if mode == "bulk_pause" {
				paused := false
				_, err = accounts.BulkUpdate(t.Context(), []int64{1}, service.AccountBulkUpdate{Schedulable: &paused})
				require.NoError(t, err)
			}
			cfg, err = s.Get(t.Context(), 1)
			require.NoError(t, err)
			a.Credentials = next
			ok, err = s.Activate(t.Context(), cfg, a)
			require.NoError(t, err)
			require.True(t, ok)
			var schedulable bool
			require.NoError(t, db.QueryRow(`SELECT schedulable FROM accounts WHERE id=1`).Scan(&schedulable))
			require.Equal(t, mode == "resume" || mode == "repeated_error", schedulable)
		})
	}
}
func TestAutoReloginCandidatePagination(t *testing.T) {
	db := reloginReviewDB(t)
	_, err := db.Exec(`INSERT INTO accounts(id,platform,type,status,credentials,proxy_id,error_message,schedulable) SELECT i,'openai','oauth','error','{}',42,CASE WHEN i=101 THEN 'Token refresh failed (non-retryable): invalid_grant' ELSE 'upstream status 503' END,false FROM generate_series(1,101)i;
 INSERT INTO oauth_auto_relogin(account_id,enabled,state) SELECT id,true,'ready' FROM accounts;`)
	require.NoError(t, err)
	s := &autoReloginStore{db: db}
	first, err := s.Candidates(t.Context(), 0, false)
	require.NoError(t, err)
	require.Len(t, first, 100)
	next, err := s.Candidates(t.Context(), first[99], false)
	require.NoError(t, err)
	require.Equal(t, []int64{101}, next)
}
func TestAutoReloginProxyAndDiagnosticsFencing(t *testing.T) {
	db := reloginReviewDB(t)
	s := &autoReloginStore{db: db}
	proxy := int64(42)
	a := &service.Account{ID: 1, ProxyID: &proxy, ErrorMessage: "invalid_grant", Credentials: map[string]any{"email": "demo@example.com", "_token_version": 1}}
	_, err := db.Exec(`INSERT INTO accounts(id,platform,type,status,credentials,proxy_id,error_message,schedulable) VALUES(1,'openai','oauth','error','{"email":"demo@example.com","_token_version":1}',42,'invalid_grant',false)`)
	require.NoError(t, err)
	cfg, err := s.Save(t.Context(), a, true, "synthetic")
	require.NoError(t, err)
	claim, ok, err := s.Claim(t.Context(), cfg, a)
	require.NoError(t, err)
	require.True(t, ok)
	claim, ok, err = s.BindProxy(t.Context(), claim, &service.Proxy{ID: 42, Protocol: "http", Host: "proxy.example", Port: 8080})
	require.NoError(t, err)
	require.True(t, ok)
	next := map[string]any{"email": "demo@example.com", "_token_version": 2}
	require.NoError(t, s.Progress(t.Context(), claim, "opening_authorization"))
	require.NoError(t, s.Progress(t.Context(), claim, "secret must not enter progress"))
	_, err = db.Exec(`UPDATE proxies SET port=9999 WHERE id=42`)
	require.NoError(t, err)
	ok, err = s.Stage(t.Context(), claim, a, next)
	require.NoError(t, err)
	require.False(t, ok)
	_, err = db.Exec(`UPDATE proxies SET port=8080 WHERE id=42`)
	require.NoError(t, err)
	ok, err = s.Stage(t.Context(), claim, a, next)
	require.NoError(t, err)
	require.True(t, ok)
	cfg, err = s.Get(t.Context(), 1)
	require.NoError(t, err)
	a.Credentials = next
	_, err = db.Exec(`UPDATE proxies SET status='disabled' WHERE id=42`)
	require.NoError(t, err)
	ok, err = s.Activate(t.Context(), cfg, a)
	require.NoError(t, err)
	require.False(t, ok)
	require.NoError(t, s.Finish(t.Context(), cfg, "auth_http_error", 403))
	cfg, err = s.Get(t.Context(), 1)
	require.NoError(t, err)
	require.Equal(t, "auth_http_error", cfg.Reason)
	require.Equal(t, 403, cfg.HTTPStatus)
	require.Len(t, cfg.Progress, 1)
}
func TestOAuthImportDurableCrossWorkerLifecycle(t *testing.T) {
	db := reloginReviewDB(t)
	migration, err := os.ReadFile("../../migrations/264_oauth_import_jobs.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(migration))
	require.NoError(t, err)
	store := &oauthImportAccountStore{db: db}
	entered, exited := make(chan struct{}), make(chan struct{})
	old := oauthimport.NewQueue(func(ctx context.Context, _ oauthimport.Entry, _ oauthimport.Options, progress func(string)) oauthimport.Result {
		close(entered)
		progress("waiting_email")
		<-ctx.Done()
		close(exited)
		return oauthimport.Result{State: "cancelled"}
	})
	old.SetJobStore(store)
	next := oauthimport.NewQueue(func(context.Context, oauthimport.Entry, oauthimport.Options, func(string)) oauthimport.Result {
		t.Error("replacement worker must never replay login")
		return oauthimport.Result{}
	})
	next.SetJobStore(store)
	id := uuid.NewString()
	_, err = old.Submit(t.Context(), 7, id, []oauthimport.Entry{{Line: 1, Email: "demo@example.com", Password: "synthetic-password", TOTP: "synthetic-seed", MailURL: "synthetic-mail-secret"}}, oauthimport.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = old.Cancel(7, id) })
	<-entered
	j, err := next.Get(7, id)
	require.NoError(t, err)
	require.False(t, j.Done)
	require.Len(t, j.Rows, 1)
	_, err = next.Get(8, id)
	require.ErrorIs(t, err, oauthimport.ErrNotFound)
	_, err = next.Submit(t.Context(), 7, id, nil, oauthimport.Options{})
	require.NoError(t, err)
	var payload string
	require.NoError(t, db.QueryRow(`SELECT snapshot::text FROM oauth_import_jobs WHERE job_id=$1`, id).Scan(&payload))
	for _, secret := range []string{"synthetic-password", "synthetic-seed", "synthetic-mail-secret"} {
		require.NotContains(t, payload, secret)
	}
	require.NoError(t, next.Cancel(7, id))
	select {
	case <-exited:
	case <-time.After(8 * time.Second):
		t.Fatal("remote cancellation did not reach the original worker")
	}
	require.Eventually(t, func() bool { j, err := next.Get(7, id); return err == nil && j.Done }, 5*time.Second, 20*time.Millisecond)
	dead := uuid.NewString()
	run := uuid.NewString()
	nextRetry := time.Now().Add(20 * time.Second)
	_, created, err := store.CreateJob(t.Context(), 7, run, oauthimport.Job{ID: dead, TotalRows: 2, Rows: []oauthimport.Result{{Line: 1, State: "succeeded", AccountID: 55}, {Line: 2, State: "running", Stage: "waiting_retry", RetryCount: 1, NextRetryAt: &nextRetry}}})
	require.NoError(t, err)
	require.True(t, created)
	_, err = db.Exec(`UPDATE oauth_import_jobs SET lease_until=now()-interval '1 minute' WHERE job_id=$1`, dead)
	require.NoError(t, err)
	j, err = store.GetJob(t.Context(), 7, dead)
	require.NoError(t, err)
	require.True(t, j.Done)
	require.Equal(t, "succeeded", j.Rows[0].State)
	require.Equal(t, "task_interrupted", j.Rows[1].Reason)
	require.Equal(t, 1, j.Rows[1].RetryCount)
	require.Nil(t, j.Rows[1].NextRetryAt)
	_, err = store.UpdateJob(t.Context(), 7, run, j)
	require.True(t, errors.Is(err, oauthimport.ErrNotFound))
}

func TestOAuthImportDurableRetryRemoteCancellation(t *testing.T) {
	db := reloginReviewDB(t)
	migration, err := os.ReadFile("../../migrations/264_oauth_import_jobs.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(migration))
	require.NoError(t, err)
	store := &oauthImportAccountStore{db: db}
	var calls atomic.Int32
	old := oauthimport.NewQueue(func(context.Context, oauthimport.Entry, oauthimport.Options, func(string)) oauthimport.Result {
		calls.Add(1)
		return oauthimport.Result{State: "failed", Reason: "auth_http_error", HTTPStatus: 503}
	})
	old.SetJobStore(store)
	next := oauthimport.NewQueue(func(context.Context, oauthimport.Entry, oauthimport.Options, func(string)) oauthimport.Result {
		t.Error("replacement worker must not replay authorization")
		return oauthimport.Result{}
	})
	next.SetJobStore(store)
	id := uuid.NewString()
	_, err = old.Submit(t.Context(), 7, id, []oauthimport.Entry{{Line: 1, Email: "demo@example.com", Password: "synthetic-private-password"}}, oauthimport.Options{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = old.Cancel(7, id) })
	require.Eventually(t, func() bool {
		job, err := next.Get(7, id)
		return err == nil && len(job.Rows) == 1 && job.Rows[0].NextRetryAt != nil
	}, 5*time.Second, 20*time.Millisecond)
	job, err := next.Get(7, id)
	require.NoError(t, err)
	require.False(t, job.Done)
	require.Equal(t, "running", job.Rows[0].State)
	require.Equal(t, "waiting_retry", job.Rows[0].Stage)
	require.Equal(t, "auth_http_error", job.Rows[0].Reason)
	require.Equal(t, 503, job.Rows[0].HTTPStatus)
	var raw string
	require.NoError(t, db.QueryRow(`SELECT snapshot::text FROM oauth_import_jobs WHERE job_id=$1`, id).Scan(&raw))
	require.NotContains(t, raw, "synthetic-private-password")
	require.NoError(t, next.Cancel(7, id))
	require.Eventually(t, func() bool { job, err := next.Get(7, id); return err == nil && job.Done }, 5*time.Second, 20*time.Millisecond)
	job, err = next.Get(7, id)
	require.NoError(t, err)
	require.Equal(t, int32(1), calls.Load())
	require.Equal(t, "cancelled", job.Rows[0].State)
	require.Nil(t, job.Rows[0].NextRetryAt)
	require.Zero(t, job.Rows[0].RetryCount)
}
