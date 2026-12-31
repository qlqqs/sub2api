package repository

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Wei-Shaw/sub2api/internal/service"
	policy "github.com/Wei-Shaw/sub2api/pkg/schedulingcontrol"
	"github.com/lib/pq"
)

// Directory reads the exact binding graph (including empty groups) and the
// scheduling fields needed for OAuth accounts; no credentials enter this query.
func (r *schedulingControlStore) Directory(ctx context.Context) ([]policy.Group, []*service.Account, error) {
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id,name FROM groups WHERE deleted_at IS NULL ORDER BY id`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	groups := []policy.Group{}
	for rows.Next() {
		var g policy.Group
		if err := rows.Scan(&g.ID, &g.Name); err != nil {
			return nil, nil, err
		}
		groups = append(groups, g)
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	rows.Close()
	rows, err = tx.QueryContext(ctx, `SELECT a.id,a.name,a.parent_account_id,a.concurrency,a.priority,a.load_factor,a.status,
    a.schedulable,a.updated_at,a.rate_limit_reset_at,a.expires_at,a.auto_pause_on_expired,a.overload_until,a.temp_unschedulable_until,
    COALESCE(a.temp_unschedulable_reason,''),COALESCE(a.extra,'{}'::jsonb),
    ARRAY(SELECT ag.group_id FROM account_groups ag JOIN groups g ON g.id=ag.group_id AND g.deleted_at IS NULL
        WHERE ag.account_id=a.id ORDER BY ag.group_id)
    FROM accounts a WHERE a.deleted_at IS NULL AND a.platform='openai' AND a.type='oauth' ORDER BY a.id`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	accounts := []*service.Account{}
	for rows.Next() {
		a := &service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth}
		var extra []byte
		if err = rows.Scan(&a.ID, &a.Name, &a.ParentAccountID, &a.Concurrency, &a.Priority, &a.LoadFactor, &a.Status,
			&a.Schedulable, &a.UpdatedAt, &a.RateLimitResetAt, &a.ExpiresAt, &a.AutoPauseOnExpired, &a.OverloadUntil, &a.TempUnschedulableUntil,
			&a.TempUnschedulableReason, &extra, pq.Array(&a.GroupIDs)); err != nil {
			return nil, nil, err
		}
		if err = json.Unmarshal(extra, &a.Extra); err != nil {
			return nil, nil, err
		}
		accounts = append(accounts, a)
	}
	if err = rows.Err(); err != nil {
		return nil, nil, err
	}
	return groups, accounts, tx.Commit()
}
