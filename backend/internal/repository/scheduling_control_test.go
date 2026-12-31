package repository

import (
	"database/sql"
	"os"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	policy "github.com/Wei-Shaw/sub2api/pkg/schedulingcontrol"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestSchedulingControlPostgresTransitions(t *testing.T) {
	dsn := os.Getenv("POOL_TEST_PG")
	if dsn == "" {
		t.Skip("set POOL_TEST_PG to a disposable PostgreSQL database")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	schema := pq.QuoteIdentifier("control_" + uuid.NewString()[:8])
	_, err = db.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	scoped, err := sql.Open("postgres", dsn+" search_path="+schema)
	require.NoError(t, err)
	defer scoped.Close()
	_, err = scoped.Exec(`CREATE TABLE accounts(id bigint PRIMARY KEY,status text DEFAULT 'active',schedulable boolean,priority int,load_factor int,updated_at timestamptz DEFAULT NOW(),deleted_at timestamptz);
 CREATE TABLE oauth_auto_relogin(account_id bigint PRIMARY KEY,restore_schedulable boolean);
 CREATE TABLE sub2api_plugin_installations(id bigint PRIMARY KEY,state text,config_encrypted text,binary_sha256 text);
 CREATE TABLE scheduler_outbox(id bigserial PRIMARY KEY,event_type text,account_id bigint,group_id bigint,payload jsonb,created_at timestamptz DEFAULT now(),dedup_key text);
 CREATE UNIQUE INDEX control_outbox_dedup ON scheduler_outbox(dedup_key) WHERE dedup_key IS NOT NULL;
 INSERT INTO accounts(id,schedulable,priority,load_factor) VALUES(1,true,50,NULL),(2,true,70,4),(3,false,90,2);
 INSERT INTO sub2api_plugin_installations VALUES(1,'enabled','config1','sha1');`)
	require.NoError(t, err)
	migration, err := os.ReadFile("../../migrations/257_scheduling_control.sql")
	require.NoError(t, err)
	_, err = scoped.Exec(string(migration))
	require.NoError(t, err)
	migration, err = os.ReadFile("../../migrations/259_scheduling_control_groups.sql")
	require.NoError(t, err)
	_, err = scoped.Exec(string(migration))
	require.NoError(t, err)
	store := &schedulingControlStore{scoped}
	plugin := &service.PluginInstallation{ID: 1, ConfigEncrypted: "config1", BinarySHA256: "sha1"}
	snapshots := func(ids ...int64) []*service.Account {
		t.Helper()
		result := []*service.Account{}
		for _, id := range ids {
			a := &service.Account{ID: id}
			err := scoped.QueryRow(`SELECT status,schedulable,priority,load_factor,updated_at FROM accounts WHERE id=$1`, id).Scan(&a.Status, &a.Schedulable, &a.Priority, &a.LoadFactor, &a.UpdatedAt)
			require.NoError(t, err)
			result = append(result, a)
		}
		return result
	}
	records := func() []service.SchedulingControlRecord {
		t.Helper()
		r, e := store.Load(t.Context(), 1)
		require.NoError(t, e)
		return r
	}
	enabled := func() []int64 {
		t.Helper()
		rows, e := scoped.Query(`SELECT id FROM accounts WHERE schedulable ORDER BY id`)
		require.NoError(t, e)
		defer rows.Close()
		ids := []int64{}
		for rows.Next() {
			var id int64
			require.NoError(t, rows.Scan(&id))
			ids = append(ids, id)
		}
		require.NoError(t, rows.Err())
		return ids
	}
	plan := policy.Plan{ActiveTier: 0, Accounts: []policy.Patch{{ID: 1, Schedulable: true, Priority: 0, LoadFactor: 8}, {ID: 2, Schedulable: false, Priority: 10, LoadFactor: 4}}}
	_, err = store.Apply(t.Context(), plugin, snapshots(1, 2), nil, plan)
	require.NoError(t, err)
	require.Equal(t, []int64{1}, enabled())
	baseline := records()
	require.True(t, baseline[1].Original.Schedulable)
	require.Nil(t, baseline[0].Original.LoadFactor)
	// Reconciliation must not replace the saved baseline with plugin settings.
	_, err = store.Apply(t.Context(), plugin, snapshots(1, 2), records(), plan)
	require.NoError(t, err)
	require.Equal(t, baseline[1].Original, records()[1].Original)
	// Stable reconciliation does not churn account timestamps or outbox rows.
	steady := snapshots(1, 2)
	changedIDs, err := store.Apply(t.Context(), plugin, steady, records(), plan)
	require.NoError(t, err)
	require.Empty(t, changedIDs)
	require.Equal(t, steady[0].UpdatedAt, snapshots(1)[0].UpdatedAt)
	// Pausing an already plugin-paused account is a real administrator action.
	repo := &accountRepository{sql: scoped}
	priorAccounts, priorRecords := snapshots(1, 2), records()
	require.NoError(t, repo.SetSchedulable(t.Context(), 2, false))
	require.False(t, records()[1].Original.Schedulable)
	_, err = store.Apply(t.Context(), plugin, priorAccounts, priorRecords, plan)
	require.Error(t, err)
	plan.Accounts[1].Schedulable = true
	_, err = store.Apply(t.Context(), plugin, snapshots(1, 2), records(), plan)
	require.NoError(t, err)
	require.False(t, snapshots(2)[0].Schedulable)
	blocked, err := store.RecoveryAccount(t.Context(), snapshots(2)[0])
	require.NoError(t, err)
	require.False(t, blocked.Schedulable)
	require.NoError(t, repo.SetSchedulable(t.Context(), 2, true))
	plan.Accounts[1].Schedulable = false
	_, err = store.Apply(t.Context(), plugin, snapshots(1, 2), records(), plan)
	require.NoError(t, err)
	recovery, err := store.RecoveryAccount(t.Context(), snapshots(2)[0])
	require.NoError(t, err)
	require.True(t, recovery.Schedulable)
	require.False(t, snapshots(2)[0].Schedulable, "probe eligibility does not open the real switch")

	// A raw 429 changes neither the toggle nor the fault state.
	changed, err := store.Observe(t.Context(), 1, 429, nil)
	require.NoError(t, err)
	require.False(t, changed)
	require.False(t, records()[0].Fault)
	// Stale plans cannot reopen an account after an intervening 502.
	beforeAccounts, beforeRecords := snapshots(1, 2), records()
	changed, err = store.Observe(t.Context(), 1, 502, nil)
	require.NoError(t, err)
	require.True(t, changed)
	require.Empty(t, enabled())
	_, err = store.Apply(t.Context(), plugin, beforeAccounts, beforeRecords, plan)
	require.Error(t, err)
	require.Empty(t, enabled())
	require.True(t, records()[0].Fault)
	// Probe claims are exclusive. A later failure invalidates an older success.
	_, err = scoped.Exec(`UPDATE scheduling_control_accounts SET next_probe_at=NOW()-INTERVAL '1 second' WHERE account_id=1`)
	require.NoError(t, err)
	generation, ok, err := store.ClaimProbe(t.Context(), 1, 1, 60)
	require.NoError(t, err)
	require.True(t, ok)
	_, ok, err = store.ClaimProbe(t.Context(), 1, 1, 60)
	require.NoError(t, err)
	require.False(t, ok)
	_, err = store.Observe(t.Context(), 1, 503, nil)
	require.NoError(t, err)
	require.NoError(t, store.FinishProbe(t.Context(), 1, generation, true))
	require.True(t, records()[0].Fault)
	fresh := records()[0].Generation
	require.NoError(t, store.FinishProbe(t.Context(), 1, fresh, true))
	require.False(t, records()[0].Fault)
	_, err = store.Apply(t.Context(), plugin, snapshots(1, 2), records(), plan)
	require.NoError(t, err)
	require.Equal(t, []int64{1}, enabled())
	// A failure late in a multi-account switch rolls the entire switch back.
	plan.Accounts[0].Schedulable = false
	plan.Accounts[1].Schedulable = true
	stale := snapshots(1, 2)
	_, err = scoped.Exec(`UPDATE accounts SET updated_at=updated_at+INTERVAL '1 second' WHERE id=2`)
	require.NoError(t, err)
	_, err = store.Apply(t.Context(), plugin, stale, records(), plan)
	require.Error(t, err)
	require.Equal(t, []int64{1}, enabled())
	_, err = store.Apply(t.Context(), plugin, snapshots(1, 2), records(), plan)
	require.NoError(t, err)
	require.Equal(t, []int64{2}, enabled())
	// A manual field change becomes the new baseline. Disable restores owned fields.
	_, err = scoped.Exec(`UPDATE accounts SET priority=777 WHERE id=1`)
	require.NoError(t, err)
	_, err = store.Apply(t.Context(), plugin, snapshots(1, 2), records(), plan)
	require.NoError(t, err)
	_, err = store.Release(t.Context(), 1)
	require.Error(t, err, "cannot restore while plugin is active")
	_, err = scoped.Exec(`UPDATE sub2api_plugin_installations SET state='disabled' WHERE id=1`)
	require.NoError(t, err)
	_, err = store.Release(t.Context(), 1)
	require.NoError(t, err)
	require.Empty(t, records())
	restored := snapshots(1, 2, 3)
	require.True(t, restored[0].Schedulable)
	require.Equal(t, 777, restored[0].Priority)
	require.Nil(t, restored[0].LoadFactor)
	require.True(t, restored[1].Schedulable)
	require.Equal(t, 70, restored[1].Priority)
	require.Equal(t, 4, *restored[1].LoadFactor)
	require.False(t, restored[2].Schedulable)
	require.Equal(t, 90, restored[2].Priority)
	// Old results cannot clear a new incident after removal and re-enrolment.
	_, err = scoped.Exec(`UPDATE sub2api_plugin_installations SET state='enabled' WHERE id=1`)
	require.NoError(t, err)
	_, err = store.Apply(t.Context(), plugin, snapshots(1, 2), nil, plan)
	require.NoError(t, err)
	_, err = store.Observe(t.Context(), 1, 502, nil)
	require.NoError(t, err)
	require.NoError(t, store.FinishProbe(t.Context(), 1, fresh, true))
	require.True(t, records()[0].Fault)
	// Changed plugin configuration fences delayed writes.
	_, err = scoped.Exec(`UPDATE sub2api_plugin_installations SET config_encrypted='config2' WHERE id=1`)
	require.NoError(t, err)
	_, err = store.Apply(t.Context(), plugin, snapshots(1, 2), records(), plan)
	require.ErrorIs(t, err, service.ErrPluginStateChanged)

	// Adopt pre-upgrade group telemetry, then persist switches through native Apply.
	plugin.ConfigEncrypted = "config2"
	_, err = scoped.Exec(`UPDATE scheduling_control_accounts SET group_scoped=true,original='{}',applied='{}'; UPDATE accounts SET schedulable=true,priority=333 WHERE id=1`)
	require.NoError(t, err)
	native := policy.Plan{Accounts: []policy.Patch{{ID: 1, Schedulable: false, Priority: 333, LoadFactor: 2}, {ID: 2, Schedulable: true, Priority: 0, LoadFactor: 8}, {ID: 3, Schedulable: false, Priority: 90, LoadFactor: 2}}}
	_, err = store.Apply(t.Context(), plugin, snapshots(1, 2, 3), records(), native)
	require.NoError(t, err)
	require.False(t, records()[0].GroupScoped)
	require.False(t, snapshots(1)[0].Schedulable)
	require.True(t, records()[0].Original.Schedulable)
	beforeRecords = records()
	_, err = store.Observe(t.Context(), 2, 503, nil)
	require.NoError(t, err)
	require.False(t, snapshots(2)[0].Schedulable, "group fault closes the native switch")
	_, err = store.Apply(t.Context(), plugin, snapshots(1, 2, 3), beforeRecords, native)
	require.Error(t, err)
	native.Accounts = []policy.Patch{native.Accounts[0], native.Accounts[2]}
	_, err = store.Apply(t.Context(), plugin, snapshots(1, 3), records(), native)
	require.NoError(t, err)
	require.True(t, snapshots(2)[0].Schedulable, "removal restores the administrator baseline")
	_, err = scoped.Exec(`UPDATE accounts SET priority=555 WHERE id=3; UPDATE sub2api_plugin_installations SET state='disabled' WHERE id=1`)
	require.NoError(t, err)
	_, err = store.Release(t.Context(), 1)
	require.NoError(t, err)
	require.Equal(t, 555, snapshots(3)[0].Priority)
	require.True(t, snapshots(1)[0].Schedulable)
	require.Empty(t, records())

	_, err = scoped.Exec(`ALTER TABLE accounts
        ADD COLUMN name TEXT DEFAULT 'test',
        ADD COLUMN parent_account_id BIGINT,
        ADD COLUMN concurrency INT DEFAULT 3,
        ADD COLUMN rate_limit_reset_at TIMESTAMPTZ,
        ADD COLUMN expires_at TIMESTAMPTZ,
        ADD COLUMN auto_pause_on_expired BOOLEAN DEFAULT true,
        ADD COLUMN overload_until TIMESTAMPTZ,
        ADD COLUMN temp_unschedulable_until TIMESTAMPTZ,
        ADD COLUMN temp_unschedulable_reason TEXT,
        ADD COLUMN extra JSONB DEFAULT '{}',
        ADD COLUMN platform TEXT DEFAULT 'openai',
        ADD COLUMN type TEXT DEFAULT 'oauth';
        CREATE TABLE groups(id BIGINT PRIMARY KEY,name TEXT,deleted_at TIMESTAMPTZ);
        CREATE TABLE account_groups(account_id BIGINT,group_id BIGINT);
        INSERT INTO groups VALUES(7,'first',NULL),(8,'second',NULL),(9,'empty',NULL),(10,'deleted',NOW());
        INSERT INTO account_groups VALUES(1,7),(1,8),(1,10),(2,8);
        UPDATE accounts SET parent_account_id=1 WHERE id=2;
        UPDATE accounts SET type='apikey' WHERE id=3;
        UPDATE accounts SET extra='{"pool_math_status":"degraded"}' WHERE id=1;`)
	require.NoError(t, err)
	groups, accounts, err := store.Directory(t.Context())
	require.NoError(t, err)
	require.Len(t, groups, 3)
	require.Equal(t, "empty", groups[2].Name)
	require.Len(t, accounts, 2)
	require.Equal(t, []int64{7, 8}, accounts[0].GroupIDs)
	require.Equal(t, "degraded", accounts[0].Extra[service.PoolMathStatusExtraKey])
	require.Empty(t, accounts[0].Credentials)
	require.Equal(t, int64(1), *accounts[1].ParentAccountID)
	require.Equal(t, []int64{8}, accounts[1].GroupIDs)

}
