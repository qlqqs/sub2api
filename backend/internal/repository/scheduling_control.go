package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	policy "github.com/Wei-Shaw/sub2api/pkg/schedulingcontrol"
)

type schedulingControlStore struct{ db *sql.DB }

func NewSchedulingControlStore(db *sql.DB) service.SchedulingControlStore {
	return &schedulingControlStore{db}
}

const controlColumns = `account_id,original,applied,generation,fault,fault_code,ttft_ms,ttft_at,next_probe_at,group_scoped`

func scanControl(row interface{ Scan(...any) error }) (service.SchedulingControlRecord, error) {
	var r service.SchedulingControlRecord
	var original, applied []byte
	err := row.Scan(&r.AccountID, &original, &applied, &r.Generation, &r.Fault, &r.FaultCode, &r.TTFT, &r.TTFTAt, &r.NextProbe, &r.GroupScoped)
	if err != nil {
		return r, err
	}
	if err = json.Unmarshal(original, &r.Original); err != nil {
		return r, err
	}
	err = json.Unmarshal(applied, &r.Applied)
	return r, err
}
func (r *schedulingControlStore) Load(ctx context.Context, id int64) ([]service.SchedulingControlRecord, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT `+controlColumns+` FROM scheduling_control_accounts WHERE plugin_id=$1 ORDER BY account_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []service.SchedulingControlRecord{}
	for rows.Next() {
		v, err := scanControl(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, v)
	}
	return result, rows.Err()
}
func (r *schedulingControlStore) begin(ctx context.Context) (*sql.Tx, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(712924031)`); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}
func sameControl(a, b service.SchedulingControlValues) bool {
	if a.Schedulable != b.Schedulable || a.Priority != b.Priority {
		return false
	}
	if a.LoadFactor == nil || b.LoadFactor == nil {
		return a.LoadFactor == nil && b.LoadFactor == nil
	}
	return *a.LoadFactor == *b.LoadFactor
}
func readControlAccount(ctx context.Context, tx *sql.Tx, id int64) (service.SchedulingControlValues, time.Time, error) {
	var v service.SchedulingControlValues
	var updated time.Time
	err := tx.QueryRowContext(ctx, `SELECT schedulable,priority,load_factor,updated_at FROM accounts WHERE id=$1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&v.Schedulable, &v.Priority, &v.LoadFactor, &updated)
	return v, updated, err
}
func writeControlAccount(ctx context.Context, tx *sql.Tx, id int64, v service.SchedulingControlValues) error {
	if _, err := tx.ExecContext(ctx, `UPDATE accounts SET schedulable=$2,priority=$3,load_factor=$4,updated_at=NOW() WHERE id=$1 AND deleted_at IS NULL`, id, v.Schedulable, v.Priority, v.LoadFactor); err != nil {
		return err
	}
	return enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &id, nil, nil)
}

// restoreControl restores each owned field only if it still has the last
// plugin-written value, preserving independent administrator edits.
func restoreControl(ctx context.Context, tx *sql.Tx, id int64, record service.SchedulingControlRecord) error {
	if _, _, err := readControlAccount(ctx, tx, id); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	live, err := scanControl(tx.QueryRowContext(ctx, `SELECT `+controlColumns+` FROM scheduling_control_accounts WHERE account_id=$1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	record = live
	if !record.GroupScoped {
		if err := restoreLegacyFields(ctx, tx, id, record); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM scheduling_control_accounts WHERE account_id=$1`, id)
	return err
}
func restoreLegacyFields(ctx context.Context, tx *sql.Tx, id int64, record service.SchedulingControlRecord) error {
	current, _, err := readControlAccount(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	next := record.RestoredValues(current)
	var status string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM accounts WHERE id=$1`, id).Scan(&status); err != nil {
		return err
	}
	if status != service.StatusActive {
		next.Schedulable = current.Schedulable
	}
	if !sameControl(current, next) {
		if err = writeControlAccount(ctx, tx, id, next); err != nil {
			return err
		}
	}
	return nil
}
func (r *schedulingControlStore) Apply(ctx context.Context, p *service.PluginInstallation, accounts []*service.Account, records []service.SchedulingControlRecord, plan policy.Plan) ([]int64, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var active bool
	err = tx.QueryRowContext(ctx, `SELECT state='enabled' AND config_encrypted=$2 AND binary_sha256=$3 FROM sub2api_plugin_installations WHERE id=$1 FOR UPDATE`, p.ID, p.ConfigEncrypted, p.BinarySHA256).Scan(&active)
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, service.ErrPluginStateChanged
	}
	snapshots := map[int64]*service.Account{}
	for _, a := range accounts {
		snapshots[a.ID] = a
	}
	old := map[int64]service.SchedulingControlRecord{}
	for _, v := range records {
		old[v.AccountID] = v
	}
	patches := map[int64]policy.Patch{}
	for _, v := range plan.Accounts {
		patches[v.ID] = v
	}
	// Lock in account order and validate before committing any layer change.
	ids := make([]int64, 0, len(accounts)+len(records))
	seen := map[int64]bool{}
	for _, a := range accounts {
		ids = append(ids, a.ID)
		seen[a.ID] = true
	}
	for _, v := range records {
		if !seen[v.AccountID] {
			ids = append(ids, v.AccountID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	changed := []int64{}
	for _, id := range ids {
		a, keep := snapshots[id]
		current, updated, err := readControlAccount(ctx, tx, id)
		if errors.Is(err, sql.ErrNoRows) && !keep {
			if err := restoreControl(ctx, tx, id, old[id]); err != nil {
				return nil, err
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		record, exists := old[id]
		live, loadErr := scanControl(tx.QueryRowContext(ctx, `SELECT `+controlColumns+` FROM scheduling_control_accounts WHERE account_id=$1 AND plugin_id=$2 FOR UPDATE`, id, p.ID))
		if exists && (loadErr != nil || live.Generation != record.Generation) {
			return nil, errors.New("账号控制状态已变化，等待下一轮更新")
		}
		if !exists && loadErr == nil {
			return nil, errors.New("账号控制状态已变化，等待下一轮更新")
		}
		if loadErr != nil && !errors.Is(loadErr, sql.ErrNoRows) {
			return nil, loadErr
		}
		if !keep {
			if err := restoreControl(ctx, tx, id, live); err != nil {
				return nil, err
			}
			changed = append(changed, id)
			continue
		}
		if !updated.Equal(a.UpdatedAt) {
			return nil, errors.New("账号快照已变化，等待下一轮更新")
		}
		baseline := current
		if exists && !live.GroupScoped {
			baseline = live.RestoredValues(current)
			if a.Status == service.StatusError {
				baseline.Schedulable = live.Original.Schedulable
			}
		}
		patch, ok := patches[id]
		if !ok {
			return nil, errors.New("账号设置缺失")
		}
		desired := service.SchedulingControlValues{Schedulable: patch.Schedulable && baseline.Schedulable, Priority: patch.Priority, LoadFactor: &patch.LoadFactor}
		if a.Status != "" && a.Status != service.StatusActive {
			desired.Schedulable = false
		}
		originalJSON, _ := json.Marshal(baseline)
		appliedJSON, _ := json.Marshal(desired)
		if !exists {
			_, err = tx.ExecContext(ctx, `INSERT INTO scheduling_control_accounts(account_id,plugin_id,original,applied) VALUES($1,$2,$3,$4)`, id, p.ID, originalJSON, appliedJSON)
		} else if live.GroupScoped || !sameControl(live.Original, baseline) || !sameControl(live.Applied, desired) {
			_, err = tx.ExecContext(ctx, `UPDATE scheduling_control_accounts SET group_scoped=false,original=$2,applied=$3,generation=nextval('scheduling_control_generation_seq'),probe_until=NULL,updated_at=now() WHERE account_id=$1`, id, originalJSON, appliedJSON)
		}
		if err != nil {
			return nil, err
		}
		if !sameControl(current, desired) {
			if err = writeControlAccount(ctx, tx, id, desired); err != nil {
				return nil, err
			}
			changed = append(changed, id)
		}
	}

	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return changed, nil
}
func (r *schedulingControlStore) Release(ctx context.Context, id int64) ([]int64, error) {
	tx, err := r.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var state string
	if err := tx.QueryRowContext(ctx, `SELECT state FROM sub2api_plugin_installations WHERE id=$1 FOR UPDATE`, id).Scan(&state); err != nil {
		return nil, err
	}
	if state == service.PluginStateEnabled || state == service.PluginStateStarting {
		return nil, service.ErrPluginStateChanged
	}
	rows, err := tx.QueryContext(ctx, `SELECT `+controlColumns+` FROM scheduling_control_accounts WHERE plugin_id=$1 ORDER BY account_id`, id)
	if err != nil {
		return nil, err
	}
	records := []service.SchedulingControlRecord{}
	for rows.Next() {
		v, e := scanControl(rows)
		if e != nil {
			rows.Close()
			return nil, e
		}
		records = append(records, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, v := range records {
		if err = restoreControl(ctx, tx, v.AccountID, v); err != nil {
			return nil, err
		}
		ids = append(ids, v.AccountID)
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return ids, nil
}
func (r *schedulingControlStore) Observe(ctx context.Context, id int64, status int, ttft *int) (bool, error) {
	if status != 502 && status != 503 {
		if ttft == nil || *ttft <= 0 {
			return false, nil
		}
		_, err := r.db.ExecContext(ctx, `UPDATE scheduling_control_accounts SET ttft_ms=CASE WHEN ttft_ms IS NULL OR ttft_at < NOW()-INTERVAL '15 minutes' THEN $2 ELSE 0.2*$2+0.8*ttft_ms END,ttft_at=NOW() WHERE account_id=$1`, id, *ttft)
		return false, err
	}
	tx, err := r.begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	current, _, err := readControlAccount(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	record, err := scanControl(tx.QueryRowContext(ctx, `SELECT `+controlColumns+` FROM scheduling_control_accounts WHERE account_id=$1 FOR UPDATE`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var enabled bool
	err = tx.QueryRowContext(ctx, `SELECT p.state='enabled' FROM sub2api_plugin_installations p JOIN scheduling_control_accounts s ON s.plugin_id=p.id WHERE s.account_id=$1 FOR UPDATE OF p`, id).Scan(&enabled)
	if err != nil {
		return false, err
	}
	if !enabled {
		return false, nil
	}
	if record.GroupScoped {
		_, err = tx.ExecContext(ctx, `UPDATE scheduling_control_accounts SET fault=true,fault_code=$2,generation=nextval('scheduling_control_generation_seq'),next_probe_at=GREATEST(next_probe_at,NOW()+INTERVAL '30 seconds'),updated_at=NOW() WHERE account_id=$1`, id, status)
		if err != nil {
			return false, err
		}
		return true, tx.Commit()
	}
	if !sameControl(current, record.Applied) {
		return false, nil
	}
	next := current
	next.Schedulable = false
	if !sameControl(next, current) {
		if err = writeControlAccount(ctx, tx, id, next); err != nil {
			return false, err
		}
	}
	raw, _ := json.Marshal(next)
	_, err = tx.ExecContext(ctx, `UPDATE scheduling_control_accounts SET applied=$2,fault=TRUE,fault_code=$3,generation=nextval('scheduling_control_generation_seq'),next_probe_at=GREATEST(next_probe_at,NOW()+INTERVAL '30 seconds'),updated_at=NOW() WHERE account_id=$1`, id, raw, status)
	if err != nil {
		return false, err
	}
	return true, tx.Commit()
}
func (r *schedulingControlStore) ClaimProbe(ctx context.Context, pluginID, id int64, seconds int) (int64, bool, error) {
	var generation int64
	err := r.db.QueryRowContext(ctx, `UPDATE scheduling_control_accounts s SET probe_config=(SELECT config_encrypted FROM sub2api_plugin_installations WHERE id=s.plugin_id),probe_until=NOW()+INTERVAL '30 seconds',next_probe_at=NOW()+$3*INTERVAL '1 second' WHERE account_id=$1 AND plugin_id=$2 AND fault AND next_probe_at<=NOW() AND (probe_until IS NULL OR probe_until<NOW()) AND EXISTS(SELECT 1 FROM sub2api_plugin_installations p WHERE p.id=s.plugin_id AND p.state='enabled') RETURNING generation`, id, pluginID, seconds).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return generation, err == nil, err
}
func (r *schedulingControlStore) FinishProbe(ctx context.Context, id, generation int64, success bool) error {
	_, err := r.db.ExecContext(ctx, `UPDATE scheduling_control_accounts s SET fault=CASE WHEN $3 THEN FALSE ELSE fault END,probe_until=NULL,generation=nextval('scheduling_control_generation_seq'),updated_at=NOW() WHERE account_id=$1 AND generation=$2 AND probe_until IS NOT NULL AND EXISTS(SELECT 1 FROM sub2api_plugin_installations p WHERE p.id=s.plugin_id AND p.state='enabled' AND p.config_encrypted=s.probe_config)`, id, generation, success)
	return err
}

func (r *schedulingControlStore) RecoveryAccount(ctx context.Context, a *service.Account) (*service.Account, error) {
	if a == nil || a.Schedulable {
		return a, nil
	}
	var owned bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM scheduling_control_accounts s JOIN sub2api_plugin_installations p ON p.id=s.plugin_id WHERE s.account_id=$1 AND NOT s.group_scoped AND p.state='enabled' AND s.original->>'schedulable'='true' AND s.applied->>'schedulable'='false')`, a.ID).Scan(&owned)
	if err != nil {
		return nil, err
	}
	if !owned {
		return a, nil
	}
	copy := *a
	copy.Schedulable = true
	return &copy, nil
}
