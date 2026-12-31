package repository

import (
	"database/sql"
	"encoding/json"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func retryFixture(t *testing.T) (*sql.DB, *autoReloginStore, *service.Account, service.AutoReloginConfig) {
	t.Helper()
	db := reloginReviewDB(t)
	store := &autoReloginStore{db: db}
	id := int64(42)
	a := &service.Account{ID: 1, Platform: "openai", Type: "oauth", Status: "error", ProxyID: &id, ErrorMessage: "Token refresh failed (non-retryable): invalid_grant", Credentials: map[string]any{"email": "demo@example.com", "chatgpt_account_id": "team-1", "refresh_token": "synthetic-refresh", "_token_version": 1}}
	raw, err := json.Marshal(a.Credentials)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO accounts(id,platform,type,status,credentials,proxy_id,error_message,schedulable) VALUES(1,'openai','oauth','error',$1,42,$2,false)`, string(raw), a.ErrorMessage)
	require.NoError(t, err)
	cfg, err := store.Save(t.Context(), a, true, "synthetic-login")
	require.NoError(t, err)
	claim, ok, err := store.Claim(t.Context(), cfg, a)
	require.NoError(t, err)
	require.True(t, ok)
	claim, ok, err = store.BindProxy(t.Context(), claim, &service.Proxy{ID: 42, Protocol: "http", Host: "proxy.example", Port: 8080})
	require.NoError(t, err)
	require.True(t, ok)
	return db, store, a, claim
}

func TestAutoReloginPersistentRetryLimitAndLease(t *testing.T) {
	db, store, a, claim := retryFixture(t)
	for attempt := 0; attempt < 3; attempt++ {
		before := time.Now()
		require.NoError(t, store.Finish(t.Context(), claim, "auth_http_error", 503))
		cfg, err := store.Get(t.Context(), 1)
		require.NoError(t, err)
		require.Equal(t, attempt, cfg.RetryCount)
		require.Equal(t, "auth_http_error", cfg.Reason)
		require.Equal(t, 503, cfg.HTTPStatus)
		if attempt == 2 {
			require.Equal(t, "blocked", cfg.State)
			require.Nil(t, cfg.NextRetryAt)
			ids, err := store.Candidates(t.Context(), 0, false)
			require.NoError(t, err)
			require.Empty(t, ids)
			_, ok, err := store.Claim(t.Context(), cfg, a)
			require.NoError(t, err)
			require.False(t, ok)
			break
		}
		require.Equal(t, "retry_wait", cfg.State)
		require.NotNil(t, cfg.NextRetryAt)
		require.GreaterOrEqual(t, cfg.NextRetryAt.Sub(before), 9*time.Second)
		require.LessOrEqual(t, cfg.NextRetryAt.Sub(before), 31*time.Second)
		// Duplicate finalization must neither consume another retry nor move its date.
		require.NoError(t, store.Finish(t.Context(), claim, "timeout", 0))
		repeated, err := store.Get(t.Context(), 1)
		require.NoError(t, err)
		require.Equal(t, cfg.NextRetryAt, repeated.NextRetryAt)
		ids, err := store.Candidates(t.Context(), 0, true)
		require.NoError(t, err)
		require.Empty(t, ids)
		_, ok, err := store.Claim(t.Context(), cfg, a)
		require.NoError(t, err)
		require.False(t, ok)
		_, err = db.Exec(`UPDATE oauth_auto_relogin SET next_retry_at=now()-interval '1 second' WHERE account_id=1`)
		require.NoError(t, err)
		// Recreate the repository to model another process picking up persisted work.
		store = &autoReloginStore{db: db}
		ids, err = store.Candidates(t.Context(), 0, true)
		require.NoError(t, err)
		require.Equal(t, []int64{1}, ids)
		var winners atomic.Int32
		var lock sync.Mutex
		var next service.AutoReloginConfig
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				c, ok, err := store.Claim(t.Context(), cfg, a)
				if err != nil {
					t.Error(err)
				}
				if ok {
					winners.Add(1)
					lock.Lock()
					next = c
					lock.Unlock()
				}
			})
		}
		wg.Wait()
		require.Equal(t, int32(1), winners.Load())
		claim = next
		require.Equal(t, attempt+1, claim.RetryCount)
		require.Nil(t, claim.NextRetryAt)
		require.Equal(t, cfg.ProxyFingerprint, claim.ProxyFingerprint)
		require.Equal(t, cfg.AttemptFingerprint, claim.AttemptFingerprint)
	}
	cfg, err := store.Save(t.Context(), a, true, "synthetic-login")
	require.NoError(t, err)
	require.Zero(t, cfg.RetryCount)
	require.Nil(t, cfg.NextRetryAt)
	require.Empty(t, cfg.AttemptFingerprint)
}

func TestAutoReloginRetryConfigurationFences(t *testing.T) {
	for _, mode := range []string{"credentials", "workspace", "proxy_id", "error_recovered", "proxy_endpoint", "global_off", "account_off"} {
		t.Run(mode, func(t *testing.T) {
			db, store, a, claim := retryFixture(t)
			require.NoError(t, store.Finish(t.Context(), claim, "auth_navigation_timeout", 0))
			cfg, err := store.Get(t.Context(), 1)
			require.NoError(t, err)
			_, err = db.Exec(`UPDATE oauth_auto_relogin SET next_retry_at=now()-interval '1 second' WHERE account_id=1`)
			require.NoError(t, err)
			switch mode {
			case "credentials":
				_, err = db.Exec(`UPDATE accounts SET credentials=credentials||'{"refresh_token":"manual-replacement"}' WHERE id=1`)
			case "workspace":
				_, err = db.Exec(`UPDATE accounts SET credentials=credentials||'{"chatgpt_account_id":"other-workspace"}' WHERE id=1`)
			case "proxy_id":
				_, err = db.Exec(`UPDATE accounts SET proxy_id=99 WHERE id=1`)
			case "error_recovered":
				_, err = db.Exec(`UPDATE accounts SET status='active',error_message='' WHERE id=1`)
			case "proxy_endpoint":
				_, err = db.Exec(`UPDATE proxies SET port=8081 WHERE id=42`)
			case "global_off":
				settings, e := NewPoolMathStore(db).Settings(t.Context())
				require.NoError(t, e)
				settings.AutoReloginEnabled = false
				err = NewPoolMathStore(db).UpdateSettings(t.Context(), settings)
			case "account_off":
				_, err = store.Save(t.Context(), a, false, "")
			}
			require.NoError(t, err)
			ids, err := store.Candidates(t.Context(), 0, true)
			require.NoError(t, err)
			if mode == "proxy_endpoint" {
				require.Equal(t, []int64{1}, ids)
				retry, ok, err := store.Claim(t.Context(), cfg, a)
				require.NoError(t, err)
				require.True(t, ok)
				_, ok, err = store.BindProxy(t.Context(), retry, &service.Proxy{ID: 42, Protocol: "http", Host: "proxy.example", Port: 8081})
				require.NoError(t, err)
				require.False(t, ok, "must not bind a new endpoint on retry")
			} else {
				require.Empty(t, ids)
				_, ok, err := store.Claim(t.Context(), cfg, a)
				require.NoError(t, err)
				require.False(t, ok)
			}
		})
	}
}

func TestAutoReloginManualVerificationNeverQueuesRetry(t *testing.T) {
	for _, reason := range []string{"captcha_required", "login_rejected", "manual_required", "mailbox_url_missing", "token_exchange_failed", "configuration_changed", "unknown"} {
		t.Run(reason, func(t *testing.T) {
			_, store, _, claim := retryFixture(t)
			require.NoError(t, store.Finish(t.Context(), claim, reason, 403))
			cfg, err := store.Get(t.Context(), 1)
			require.NoError(t, err)
			require.Equal(t, "blocked", cfg.State)
			require.Nil(t, cfg.NextRetryAt)
			require.Zero(t, cfg.RetryCount)
			expected := reason
			if reason == "unknown" {
				expected = "browser_failed"
			}
			require.Equal(t, expected, cfg.Reason)
			ids, err := store.Candidates(t.Context(), 0, false)
			require.NoError(t, err)
			require.Empty(t, ids)
		})
	}
}

func TestAutoReloginSyncFailureNeverRepeatsBrowser(t *testing.T) {
	_, store, a, claim := retryFixture(t)
	ok, err := store.Stage(t.Context(), claim, a, map[string]any{"email": "demo@example.com", "_token_version": 2})
	require.NoError(t, err)
	require.True(t, ok)
	cfg, err := store.Get(t.Context(), 1)
	require.NoError(t, err)
	require.NoError(t, store.Finish(t.Context(), cfg, "timeout", 0))
	cfg, err = store.Get(t.Context(), 1)
	require.NoError(t, err)
	require.Equal(t, "blocked", cfg.State)
	require.Nil(t, cfg.NextRetryAt)
}

func TestAutoReloginRetrySuccessResetsNextIncidentBudget(t *testing.T) {
	db, store, a, claim := retryFixture(t)
	require.NoError(t, store.Finish(t.Context(), claim, "auth_navigation_failed", 0))
	_, err := db.Exec(`UPDATE oauth_auto_relogin SET next_retry_at=now()-interval '1 second' WHERE account_id=1`)
	require.NoError(t, err)
	cfg, err := store.Get(t.Context(), 1)
	require.NoError(t, err)
	claim, ok, err := store.Claim(t.Context(), cfg, a)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, 1, claim.RetryCount)
	next := map[string]any{"email": "demo@example.com", "chatgpt_account_id": "team-1", "refresh_token": "synthetic-replaced", "_token_version": 2}
	ok, err = store.Stage(t.Context(), claim, a, next)
	require.NoError(t, err)
	require.True(t, ok)
	cfg, err = store.Get(t.Context(), 1)
	require.NoError(t, err)
	a.Credentials = next
	ok, err = store.Activate(t.Context(), cfg, a)
	require.NoError(t, err)
	require.True(t, ok)
	cfg, err = store.Get(t.Context(), 1)
	require.NoError(t, err)
	require.Equal(t, 1, cfg.RetryCount)
	require.Nil(t, cfg.NextRetryAt)
	_, err = db.Exec(`UPDATE accounts SET status='error',error_message=$1 WHERE id=1`, a.ErrorMessage)
	require.NoError(t, err)
	claim, ok, err = store.Claim(t.Context(), cfg, a)
	require.NoError(t, err)
	require.True(t, ok)
	require.Zero(t, claim.RetryCount)
	require.Empty(t, claim.ProxyFingerprint)
	require.NotEqual(t, cfg.AttemptFingerprint, claim.AttemptFingerprint)
}
