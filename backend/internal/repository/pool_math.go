package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

type poolMathStore struct{ db *sql.DB }

func NewPoolMathStore(db *sql.DB) service.PoolMathStore { return &poolMathStore{db} }

func (r *poolMathStore) Settings(ctx context.Context) (service.PoolSettings, error) {
	var s service.PoolSettings
	var bank []byte
	err := r.db.QueryRowContext(ctx, `SELECT math_enabled,poll_minutes,questions,auto_relogin_enabled,math_model,math_reasoning_effort FROM pool_settings WHERE id`).Scan(&s.MathEnabled, &s.PollMinutes, &bank, &s.AutoReloginEnabled, &s.MathModel, &s.MathReasoningEffort)
	if err != nil {
		return s, err
	}
	if err = json.Unmarshal(bank, &s.Questions); err != nil {
		return s, err
	}
	err = s.Validate()
	return s, err
}

func (r *poolMathStore) UpdateSettings(ctx context.Context, s service.PoolSettings) error {
	if err := s.Validate(); err != nil {
		return err
	}
	bank, err := json.Marshal(s.Questions)
	if err != nil {
		return err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `UPDATE pool_settings SET math_enabled=$1,poll_minutes=$2,questions=$3::jsonb,auto_relogin_enabled=$4,math_model=$5,math_reasoning_effort=$6,
 math_revision=math_revision+CASE WHEN (math_enabled,questions,math_model,math_reasoning_effort) IS DISTINCT FROM ($1,$3::jsonb,$5,$6) THEN 1 ELSE 0 END WHERE id`, s.MathEnabled, s.PollMinutes, string(bank), s.AutoReloginEnabled, s.MathModel, s.MathReasoningEffort)
	if err != nil {
		return err
	}
	if !s.AutoReloginEnabled {
		// Invalidate live authorization leases on every replica without deleting saved credentials.
		_, err = tx.ExecContext(ctx, `UPDATE oauth_auto_relogin SET revision=revision+1,state='ready',reason='',lease_until=NULL WHERE enabled AND state='running'`)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Recovery ignores only a pause owned by the enabled controller. A manual
// pause updates original.schedulable=false and immediately removes eligibility.
const poolMathSchedulableSQL = `(a.schedulable OR (a.extra->>'pool_math_status'='degraded' AND EXISTS (
 SELECT 1 FROM scheduling_control_accounts c JOIN sub2api_plugin_installations p ON p.id=c.plugin_id
 WHERE c.account_id=a.id AND NOT c.group_scoped AND p.state='enabled'
 AND c.original->>'schedulable'='true' AND c.applied->>'schedulable'='false')))`

func (r *poolMathStore) ClaimMath(ctx context.Context) (*service.PoolMathJob, error) {
	var j service.PoolMathJob
	err := r.db.QueryRowContext(ctx, `
 WITH settings AS MATERIALIZED (SELECT * FROM pool_settings WHERE id AND math_enabled FOR SHARE),
 candidate AS (SELECT a.id,s.math_revision,s.questions,s.poll_minutes,s.math_model,s.math_reasoning_effort
     FROM settings s JOIN accounts a ON a.deleted_at IS NULL AND a.platform='openai' AND a.type='oauth' AND a.parent_account_id IS NULL
     LEFT JOIN pool_math_accounts m ON m.account_id=a.id
     WHERE `+poolMathSchedulableSQL+` AND a.status='active' AND COALESCE(a.extra->>'synthetic_ui_test','false') <> 'true'
       AND (a.expires_at IS NULL OR a.expires_at > now() OR NOT a.auto_pause_on_expired)
       AND (a.rate_limit_reset_at IS NULL OR a.rate_limit_reset_at <= now())
       AND (a.overload_until IS NULL OR a.overload_until <= now())
       AND (a.temp_unschedulable_until IS NULL OR a.temp_unschedulable_until <= now())
       AND (m.lease_until IS NULL OR m.lease_until <= now())
       AND (m.last_checked_at IS NULL OR m.revision<>s.math_revision OR m.last_checked_at <= now()-s.poll_minutes*interval '1 minute')
     ORDER BY m.last_checked_at NULLS FIRST,a.id LIMIT 1 FOR UPDATE OF a SKIP LOCKED),
 claimed AS (INSERT INTO pool_math_accounts(account_id,revision,lease_until)
      SELECT id,math_revision,now()+interval '1 minute' FROM candidate
      ON CONFLICT(account_id) DO UPDATE SET revision=excluded.revision,lease=pool_math_accounts.lease+1,
        lease_until=excluded.lease_until,question_index=CASE WHEN pool_math_accounts.revision<>excluded.revision THEN 0 ELSE pool_math_accounts.question_index END
      WHERE (pool_math_accounts.lease_until IS NULL OR pool_math_accounts.lease_until<=now())
        AND (pool_math_accounts.last_checked_at IS NULL OR pool_math_accounts.revision<>excluded.revision
             OR pool_math_accounts.last_checked_at<=now()-(SELECT poll_minutes FROM settings)*interval '1 minute')
      RETURNING account_id,lease,question_index)
 SELECT c.account_id,c.lease,(s.questions->(c.question_index % jsonb_array_length(s.questions)))->>'question',
       (s.questions->(c.question_index % jsonb_array_length(s.questions)))->>'expected_answer',s.math_model,s.math_reasoning_effort
 FROM claimed c JOIN candidate s ON s.id=c.account_id`).Scan(&j.AccountID, &j.Lease, &j.Question, &j.ExpectedAnswer, &j.RequestedModel, &j.ReasoningEffort)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &j, nil
}

func (r *poolMathStore) FinishMath(ctx context.Context, j *service.PoolMathJob, status, answer string) ([]int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var rev int64
	err = tx.QueryRowContext(ctx, `SELECT math_revision FROM pool_settings WHERE id AND math_enabled FOR SHARE`).Scan(&rev)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var accountID int64
	err = tx.QueryRowContext(ctx, `SELECT a.id FROM accounts a WHERE a.id=$1 AND a.deleted_at IS NULL AND a.platform='openai' AND a.type='oauth' AND a.parent_account_id IS NULL AND `+poolMathSchedulableSQL+` AND a.status='active'
 AND (expires_at IS NULL OR expires_at>now() OR NOT auto_pause_on_expired)
 AND (rate_limit_reset_at IS NULL OR rate_limit_reset_at<=now())
 AND (overload_until IS NULL OR overload_until<=now())
 AND (temp_unschedulable_until IS NULL OR temp_unschedulable_until<=now()) FOR UPDATE`, j.AccountID).Scan(&accountID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var oldStatus string
	err = tx.QueryRowContext(ctx, `SELECT last_status FROM pool_math_accounts WHERE account_id=$1 AND lease=$2 AND revision=$3 AND lease_until>now() FOR UPDATE`, accountID, j.Lease, rev).Scan(&oldStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if status == "skipped" {
		_, err = tx.ExecContext(ctx, `UPDATE pool_math_accounts SET last_checked_at=now(),lease_until=NULL WHERE account_id=$1`, accountID)
		if err != nil {
			return nil, err
		}
		return nil, tx.Commit()
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO pool_math_history(account_id,status,question,expected_answer,actual_answer,reason,http_status,model,reasoning_effort) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, accountID, status, j.Question, j.ExpectedAnswer, answer, j.Reason, j.HTTPStatus, j.Model, j.ReasoningEffort)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM pool_math_history WHERE account_id=$1 AND id IN (SELECT id FROM pool_math_history WHERE account_id=$1 ORDER BY id DESC OFFSET 24)`, accountID)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `UPDATE pool_math_accounts SET last_checked_at=now(), lease_until=NULL,
 question_index=(question_index+1) % (SELECT jsonb_array_length(questions) FROM pool_settings WHERE id),
 last_status=CASE WHEN $2='inconclusive' THEN last_status ELSE $2 END WHERE account_id=$1`, accountID, status)
	if err != nil {
		return nil, err
	}
	var ids []int64
	if status != "inconclusive" && oldStatus != status {
		// The account trigger writes the verified result to the reserved key for the parent and shadows.
		rows, err := tx.QueryContext(ctx, `UPDATE accounts SET extra=extra,updated_at=now() WHERE (id=$1 OR parent_account_id=$1) AND deleted_at IS NULL RETURNING id`, accountID)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			if err = rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			ids = append(ids, id)
		}
		if err = rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
		for _, id := range ids {
			if err = enqueueSchedulerOutbox(ctx, tx, service.SchedulerOutboxEventAccountChanged, &id, nil, nil); err != nil {
				return nil, err
			}
		}
	}
	return ids, tx.Commit()
}

func (r *poolMathStore) History(ctx context.Context, ids []int64, summaryOnly bool) (map[int64][]service.PoolMathResult, error) {
	result := make(map[int64][]service.PoolMathResult, len(ids))
	for _, id := range ids {
		result[id] = []service.PoolMathResult{}
	}
	// The list view polls status bars for many accounts. Select text only for details.
	fields, limit := "h.question,h.expected_answer,h.actual_answer,h.reason,h.http_status,h.model,h.reasoning_effort", 24
	if summaryOnly {
		fields, limit = "'','','','',0,'',''", 24
	}
	rows, err := r.db.QueryContext(ctx, `SELECT a.id,h.status,`+fields+`,h.checked_at
 FROM accounts a CROSS JOIN LATERAL (SELECT * FROM pool_math_history WHERE account_id=coalesce(a.parent_account_id,a.id) ORDER BY id DESC LIMIT $2) h
 WHERE a.id=ANY($1) AND a.deleted_at IS NULL ORDER BY a.id,h.id DESC`, pq.Array(ids), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var h service.PoolMathResult
		if err = rows.Scan(&id, &h.Status, &h.Question, &h.ExpectedAnswer, &h.ActualAnswer, &h.Reason, &h.HTTPStatus, &h.Model, &h.ReasoningEffort, &h.CheckedAt); err != nil {
			return nil, err
		}
		result[id] = append(result[id], h)
	}
	return result, rows.Err()
}
