package repository

import (
	"database/sql"
	"os"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestPoolMathLeasesRotationAndShadowHistory(t *testing.T) {
	dsn := os.Getenv("POOL_TEST_PG")
	if dsn == "" {
		t.Skip("set POOL_TEST_PG to a disposable database")
	}
	admin, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer admin.Close()
	schema := pq.QuoteIdentifier("pool_math_" + uuid.NewString()[:8])
	_, err = admin.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	defer admin.Exec("DROP SCHEMA " + schema + " CASCADE")
	db, err := sql.Open("postgres", dsn+" search_path="+schema)
	require.NoError(t, err)
	defer db.Close()
	_, err = db.Exec(`CREATE TABLE accounts (id bigint primary key, parent_account_id bigint,platform text default 'openai', type text default 'oauth',status text default 'active',extra jsonb default '{}',deleted_at timestamptz,expires_at timestamptz,auto_pause_on_expired boolean default true,schedulable bool default true, rate_limit_reset_at timestamptz,overload_until timestamptz,temp_unschedulable_until timestamptz, updated_at timestamptz);
 CREATE TABLE sub2api_plugin_installations(id bigint PRIMARY KEY,state text);
 CREATE TABLE scheduling_control_accounts(account_id bigint PRIMARY KEY,plugin_id bigint,group_scoped boolean DEFAULT false,original jsonb,applied jsonb);
 CREATE TABLE oauth_auto_relogin (enabled boolean,state text,revision bigint,reason text,lease_until timestamptz);
 CREATE TABLE scheduler_outbox (id bigserial primary key,event_type text,account_id bigint,group_id bigint,payload jsonb,created_at timestamptz default now(),dedup_key text);
 CREATE UNIQUE INDEX outbox_dedup ON scheduler_outbox(dedup_key) WHERE dedup_key IS NOT NULL;
 INSERT INTO accounts(id) VALUES (1); INSERT INTO accounts(id,parent_account_id) VALUES(2,1);`)
	require.NoError(t, err)
	raw, err := os.ReadFile("../../migrations/258_pool_math.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = db.Exec(string(raw))
		require.NoError(t, err)
	}
	raw, err = os.ReadFile("../../migrations/261_pool_math_diagnostics.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(raw))
	require.NoError(t, err)
	raw, err = os.ReadFile("../../migrations/262_pool_math_model.sql")
	require.NoError(t, err)
	_, err = db.Exec(string(raw))
	require.NoError(t, err)
	ctx := t.Context()
	store := NewPoolMathStore(db)
	s, err := store.Settings(ctx)
	require.NoError(t, err)
	require.Equal(t, 5, s.PollMinutes)
	require.Equal(t, "gpt-6.3-astra", s.MathModel)
	require.Equal(t, "low", s.MathReasoningEffort)
	require.Equal(t, "18", s.ExpectedAnswer)
	claim, err := store.ClaimMath(ctx)
	require.NoError(t, err)
	require.Nil(t, claim)
	s.MathEnabled = true
	s.Questions = append(s.Questions, service.PoolMathQuestion{Question: "21×2", ExpectedAnswer: "42"})
	require.NoError(t, store.UpdateSettings(ctx, s))
	var wg sync.WaitGroup
	winners := make(chan *service.PoolMathJob, 8)
	for range 8 {
		wg.Go(func() {
			job, e := store.ClaimMath(ctx)
			if e != nil {
				t.Error(e)
			}
			if job != nil {
				winners <- job
			}
		})
	}
	wg.Wait()
	close(winners)
	require.Len(t, winners, 1)
	j := <-winners
	require.Equal(t, s.Questions[0], j.PoolMathQuestion)
	require.Equal(t, s.MathModel, j.RequestedModel)
	require.Equal(t, s.MathReasoningEffort, j.ReasoningEffort)
	ids, err := store.FinishMath(ctx, j, "degraded", "7")
	require.NoError(t, err)
	require.ElementsMatch(t, []int64{1, 2}, ids)
	ids, err = store.FinishMath(ctx, j, "normal", "18")
	require.NoError(t, err)
	require.Empty(t, ids)
	// A new shadow inherits the current state. An unrelated edit cannot erase it.
	_, err = db.Exec(`INSERT INTO accounts(id,parent_account_id) VALUES(3,1); UPDATE accounts SET extra='{"pool_math_status":"normal","other":1}' WHERE id=1`)
	require.NoError(t, err)
	checkStatus := func(want string) {
		t.Helper()
		var count int
		require.NoError(t, db.QueryRow(`SELECT count(*) FROM accounts WHERE extra->>'pool_math_status'=$1 AND schedulable`, want).Scan(&count))
		require.Equal(t, 3, count)
	}
	checkStatus("degraded")
	claim, err = store.ClaimMath(ctx)
	require.NoError(t, err)
	require.Nil(t, claim)
	due := func() *service.PoolMathJob {
		t.Helper()
		_, err := db.Exec("UPDATE pool_math_accounts SET last_checked_at=now()-interval '1 day',lease_until=null")
		require.NoError(t, err)
		j, err := store.ClaimMath(ctx)
		require.NoError(t, err)
		require.NotNil(t, j)
		return j
	}
	j = due()
	require.Equal(t, s.Questions[1], j.PoolMathQuestion)
	j.Reason, j.HTTPStatus, j.Model = "upstream_http_error", 503, "mock-model"
	ids, err = store.FinishMath(ctx, j, "inconclusive", "")
	require.NoError(t, err)
	require.Empty(t, ids)
	checkStatus("degraded")
	j = due()
	ids, err = store.FinishMath(ctx, j, "normal", j.ExpectedAnswer)
	require.NoError(t, err)
	require.ElementsMatch(t, []int64{1, 2, 3}, ids)
	checkStatus("normal")
	history, err := store.History(ctx, []int64{1, 2, 3, 4}, false)
	require.NoError(t, err)
	require.Len(t, history[1], 3)
	require.Equal(t, history[1], history[3])
	require.Empty(t, history[4])
	require.Equal(t, "inconclusive", history[2][1].Status)
	require.Equal(t, "upstream_http_error", history[2][1].Reason)
	require.Equal(t, 503, history[2][1].HTTPStatus)
	require.Equal(t, "mock-model", history[2][1].Model)
	require.Equal(t, "low", history[2][1].ReasoningEffort)
	require.Equal(t, "7", history[1][2].ActualAnswer)
	j = due()
	s.Questions[0].ExpectedAnswer = "99"
	require.NoError(t, store.UpdateSettings(ctx, s))
	ids, err = store.FinishMath(ctx, j, "degraded", "no")
	require.NoError(t, err)
	require.Empty(t, ids)
	checkStatus("normal")
	for range 25 {
		j = due()
		_, err = store.FinishMath(ctx, j, "normal", j.ExpectedAnswer)
		require.NoError(t, err)
	}
	history, err = store.History(ctx, []int64{1}, false)
	require.NoError(t, err)
	require.Len(t, history[1], 24)
	brief, err := store.History(ctx, []int64{1}, true)
	require.NoError(t, err)
	require.Len(t, brief[1], 24)
	require.Equal(t, history[1][0].PoolMathSample, brief[1][0].PoolMathSample)
	require.Empty(t, brief[1][0].Question)
	require.Empty(t, brief[1][0].ActualAnswer)
	require.Empty(t, brief[1][0].Reason)
	require.Empty(t, brief[1][0].Model)
	require.Zero(t, brief[1][0].HTTPStatus)
	// A disabled account cannot be claimed, including when its prior math
	// result is degraded. Re-enabling allows a subsequent recovery probe.
	_, err = db.Exec("UPDATE accounts SET schedulable=false WHERE id=1; UPDATE pool_math_accounts SET last_checked_at=now()-interval '1 day',lease_until=null")
	require.NoError(t, err)
	claim, err = store.ClaimMath(ctx)
	require.NoError(t, err)
	require.Nil(t, claim)
	_, err = db.Exec("UPDATE accounts SET schedulable=true WHERE id=1")
	require.NoError(t, err)
	claim, err = store.ClaimMath(ctx)
	require.NoError(t, err)
	require.NotNil(t, claim)
	// Closing scheduling while a request is in flight discards its result.
	beforeHistory, err := store.History(ctx, []int64{1}, false)
	require.NoError(t, err)
	_, err = db.Exec("UPDATE accounts SET schedulable=false WHERE id=1")
	require.NoError(t, err)
	ids, err = store.FinishMath(ctx, claim, "degraded", "wrong")
	require.NoError(t, err)
	require.Empty(t, ids)
	afterHistory, err := store.History(ctx, []int64{1}, false)
	require.NoError(t, err)
	require.Equal(t, beforeHistory, afterHistory)
	var enabled bool
	require.NoError(t, db.QueryRow("SELECT schedulable FROM accounts WHERE id=1").Scan(&enabled))
	require.False(t, enabled)
	// Native cooldowns suppress new jobs and discard an in-flight result.
	_, err = db.Exec("UPDATE accounts SET schedulable=true WHERE id=1")
	require.NoError(t, err)
	for _, field := range []string{"rate_limit_reset_at", "overload_until", "temp_unschedulable_until"} {
		j = due()
		_, err = db.Exec("UPDATE accounts SET " + field + "=now()+interval '6 days' WHERE id=1; UPDATE pool_math_accounts SET lease_until=NULL")
		require.NoError(t, err)
		claim, err = store.ClaimMath(ctx)
		require.NoError(t, err)
		require.Nil(t, claim)
		_, err = db.Exec("UPDATE pool_math_accounts SET lease_until=now()+interval '1 minute'")
		require.NoError(t, err)
		ids, err = store.FinishMath(ctx, j, "degraded", "wrong")
		require.NoError(t, err)
		require.Empty(t, ids)
		afterHistory, err = store.History(ctx, []int64{1}, false)
		require.NoError(t, err)
		require.Equal(t, beforeHistory, afterHistory)
		_, err = db.Exec("UPDATE accounts SET " + field + "=now()-interval '1 minute' WHERE id=1")
		require.NoError(t, err)
	}
	j = due()
	s.MathModel = "gpt-6.2-sol"
	s.MathReasoningEffort = "medium"
	require.NoError(t, store.UpdateSettings(ctx, s))
	ids, err = store.FinishMath(ctx, j, "degraded", "stale-model-result")
	require.NoError(t, err)
	require.Empty(t, ids)
	j = due()
	require.Equal(t, "gpt-6.2-sol", j.RequestedModel)
	require.Equal(t, "medium", j.ReasoningEffort)
	// A degraded account paused by the controller can recover without opening the
	// native switch. A same-value manual pause removes that exception.
	_, err = db.Exec(`UPDATE pool_math_accounts SET last_status='degraded',last_checked_at=now()-interval '1 day',lease_until=NULL; UPDATE accounts SET schedulable=false,extra=extra WHERE id=1;
 INSERT INTO sub2api_plugin_installations VALUES(3,'enabled');
 INSERT INTO scheduling_control_accounts(account_id,plugin_id,original,applied) VALUES(1,3,'{"schedulable":true}','{"schedulable":false}');`)
	require.NoError(t, err)
	j, err = store.ClaimMath(ctx)
	require.NoError(t, err)
	require.NotNil(t, j)
	ids, err = store.FinishMath(ctx, j, "normal", j.ExpectedAnswer)
	require.NoError(t, err)
	require.NotEmpty(t, ids)
	require.NoError(t, db.QueryRow(`SELECT schedulable FROM accounts WHERE id=1`).Scan(&enabled))
	require.False(t, enabled)
	_, err = db.Exec(`UPDATE pool_math_accounts SET last_status='degraded',last_checked_at=now()-interval '1 day',lease_until=NULL; UPDATE accounts SET extra=extra WHERE id=1;
 UPDATE scheduling_control_accounts SET original='{"schedulable":false}' WHERE account_id=1;`)
	require.NoError(t, err)
	j, err = store.ClaimMath(ctx)
	require.NoError(t, err)
	require.Nil(t, j)

}
