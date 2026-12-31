package repository

import (
	"database/sql"
	"encoding/json"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestAutoReloginPostgresTransitionsAndFencing(t *testing.T) {
	dsn := os.Getenv("POOL_TEST_PG")
	if dsn == "" {
		t.Skip("set POOL_TEST_PG to a disposable test database")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	schema := pq.QuoteIdentifier("relogin_" + uuid.NewString()[:8])
	_, err = db.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	scoped, err := sql.Open("postgres", dsn+" search_path="+schema)
	require.NoError(t, err)
	defer scoped.Close()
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

	id := int64(42)
	a := &service.Account{ID: 1, Platform: "openai", Type: "oauth", Status: "error", ErrorMessage: "Token refresh failed (non-retryable): invalid_grant", ProxyID: &id, Credentials: map[string]any{"email": "demo@example.com", "refresh_token": "old-refresh", "_token_version": int64(1)}}
	raw, _ := json.Marshal(a.Credentials)
	_, err = scoped.Exec(`INSERT INTO accounts(id,platform,type,status,credentials,proxy_id,error_message,schedulable) VALUES(1,'openai','oauth','error',$1,42,$2,false)`, string(raw), a.ErrorMessage)
	require.NoError(t, err)
	store := &autoReloginStore{db: scoped}
	cfg, err := store.Save(t.Context(), a, true, "synthetic-cipher")
	require.NoError(t, err)
	var winners atomic.Int32
	var mu sync.Mutex
	var claim service.AutoReloginConfig
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			c, ok, err := store.Claim(t.Context(), cfg, a)
			if err != nil {
				t.Error(err)
			}
			if ok {
				winners.Add(1)
				mu.Lock()
				claim = c
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	require.Equal(t, int32(1), winners.Load())
	ok, err := store.Valid(t.Context(), claim, a)
	require.NoError(t, err)
	require.True(t, ok)
	pool := NewPoolMathStore(scoped)
	settings, err := pool.Settings(t.Context())
	require.NoError(t, err)
	settings.AutoReloginEnabled = false
	require.NoError(t, pool.UpdateSettings(t.Context(), settings))
	ok, err = store.Valid(t.Context(), claim, a)
	require.NoError(t, err)
	require.False(t, ok)
	blocked, err := store.Candidates(t.Context(), 0, false)
	require.NoError(t, err)
	require.Empty(t, blocked)
	retained, err := store.Get(t.Context(), a.ID)
	require.NoError(t, err)
	require.True(t, retained.HasCredentials)
	_, ok, err = store.Claim(t.Context(), retained, a)
	require.NoError(t, err)
	require.False(t, ok)
	settings.AutoReloginEnabled = true
	require.NoError(t, pool.UpdateSettings(t.Context(), settings))
	_, err = store.Save(t.Context(), a, false, "")
	require.NoError(t, err)
	ok, err = store.Stage(t.Context(), claim, a, map[string]any{"_token_version": int64(2)})
	require.NoError(t, err)
	require.False(t, ok)
	cfg, err = store.Get(t.Context(), a.ID)
	require.NoError(t, err)
	require.Empty(t, cfg.Encrypted)
	require.False(t, cfg.Enabled)
	cfg, err = store.Save(t.Context(), a, true, "replacement-cipher")
	require.NoError(t, err)
	claim, ok, err = store.Claim(t.Context(), cfg, a)
	require.NoError(t, err)
	require.True(t, ok)
	_, err = scoped.Exec(`UPDATE accounts SET credentials=credentials||'{"refresh_token":"manual-refresh"}'::jsonb WHERE id=1`)
	require.NoError(t, err)
	ok, err = store.Stage(t.Context(), claim, a, map[string]any{"_token_version": int64(2)})
	require.NoError(t, err)
	require.False(t, ok)
	_, err = scoped.Exec(`UPDATE accounts SET credentials=$1 WHERE id=1`, string(raw))
	require.NoError(t, err)
	claim, ok, err = store.BindProxy(t.Context(), claim, &service.Proxy{ID: 42, Protocol: "http", Host: "proxy.example", Port: 8080, Status: "active"})
	require.NoError(t, err)
	require.True(t, ok)
	next := map[string]any{"email": "demo@example.com", "refresh_token": "new-refresh", "_token_version": int64(2)}
	ok, err = store.Stage(t.Context(), claim, a, next)
	require.NoError(t, err)
	require.True(t, ok)
	var status string
	require.NoError(t, scoped.QueryRow(`SELECT status FROM accounts WHERE id=1`).Scan(&status))
	require.Equal(t, "error", status)
	cfg, err = store.Get(t.Context(), a.ID)
	require.NoError(t, err)
	require.Equal(t, "syncing", cfg.State)
	a.Credentials = next
	ok, err = store.Activate(t.Context(), cfg, a)
	require.NoError(t, err)
	require.True(t, ok)
	require.NoError(t, scoped.QueryRow(`SELECT status FROM accounts WHERE id=1`).Scan(&status))
	require.Equal(t, "active", status)
	cfg, err = store.Get(t.Context(), a.ID)
	require.NoError(t, err)
	require.Equal(t, "succeeded", cfg.State)
	require.NotNil(t, cfg.LastSuccess)
	var outbox int
	require.NoError(t, scoped.QueryRow(`SELECT count(*) FROM scheduler_outbox WHERE account_id=1`).Scan(&outbox))
	require.Positive(t, outbox)
	_, err = scoped.Exec(`UPDATE accounts SET status='error',error_message=$1 WHERE id=1`, a.ErrorMessage)
	require.NoError(t, err)
	claim, ok, err = store.Claim(t.Context(), cfg, a)
	require.NoError(t, err)
	require.True(t, ok)
	_, err = scoped.Exec(`UPDATE oauth_auto_relogin SET lease_until=now()-interval '1 minute' WHERE account_id=1`)
	require.NoError(t, err)
	ids, err := store.Candidates(t.Context(), 0, false)
	require.NoError(t, err)
	require.Empty(t, ids)
	cfg, err = store.Get(t.Context(), a.ID)
	require.NoError(t, err)
	require.Equal(t, "blocked", cfg.State)
	require.Equal(t, "interrupted", cfg.Reason)
	ok, err = store.Stage(t.Context(), claim, a, next)
	require.NoError(t, err)
	require.False(t, ok)
}
