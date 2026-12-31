package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/redis/go-redis/v9"
)

type proxyGroupStore struct {
	db  *sql.DB
	rdb *redis.Client
}

func NewProxyGroupStore(db *sql.DB, rdb *redis.Client) service.ProxyGroupStore {
	return &proxyGroupStore{db, rdb}
}

const proxyNodeFields = `n.id,n.group_id,n.name,n.protocol,n.host,n.port,n.username,n.enabled,n.password_encrypted,n.binding_epoch`

func scanProxyNode(row interface{ Scan(...any) error }) (service.ProxyNode, error) {
	var n service.ProxyNode
	err := row.Scan(&n.ID, &n.GroupID, &n.Name, &n.Protocol, &n.Host, &n.Port, &n.Username, &n.Enabled, &n.Encrypted, &n.BindingEpoch)
	n.HasPassword = n.Encrypted != ""
	return n, err
}

func (r *proxyGroupStore) List(ctx context.Context) ([]service.ProxyGroup, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT g.id,g.name,g.notes,g.enabled,g.revision,
 (SELECT count(*) FROM inference_exits e WHERE e.group_id=g.id)
 FROM proxy_groups g ORDER BY g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	groups := []service.ProxyGroup{}
	index := map[int64]int{}
	for rows.Next() {
		g := service.ProxyGroup{Nodes: []service.ProxyNode{}}
		if err := rows.Scan(&g.ID, &g.Name, &g.Notes, &g.Enabled, &g.Revision, &g.Accounts); err != nil {
			return nil, err
		}
		index[g.ID] = len(groups)
		groups = append(groups, g)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	nodes, err := r.db.QueryContext(ctx, `SELECT n.id,n.group_id,n.name,n.protocol,n.host,n.port,n.username,n.enabled,n.password_encrypted<>'',
 (SELECT count(*) FROM proxy_bindings b WHERE b.node_id=n.id)
 FROM proxy_nodes n ORDER BY n.id`)
	if err != nil {
		return nil, err
	}
	defer nodes.Close()
	for nodes.Next() {
		var n service.ProxyNode
		if err := nodes.Scan(&n.ID, &n.GroupID, &n.Name, &n.Protocol, &n.Host, &n.Port, &n.Username, &n.Enabled, &n.HasPassword, &n.Bindings); err != nil {
			return nil, err
		}
		if i, ok := index[n.GroupID]; ok {
			groups[i].Nodes = append(groups[i].Nodes, n)
		}
	}
	if err := nodes.Err(); err != nil {
		return nil, err
	}
	return groups, r.loadProxyActivity(ctx, groups)
}

// Activity is for display only. Cross-account counts never feed allocation.
func (r *proxyGroupStore) loadProxyActivity(ctx context.Context, groups []service.ProxyGroup) error {
	rows, err := r.db.QueryContext(ctx, `SELECT group_id,assignment FROM inference_exits`)
	if err != nil {
		return err
	}
	defer rows.Close()
	assignments := map[int64][]string{}
	for rows.Next() {
		var g int64
		var assignment string
		if err := rows.Scan(&g, &assignment); err != nil {
			return err
		}
		assignments[g] = append(assignments[g], assignment)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, g := range groups {
		if len(assignments[g.ID]) == 0 {
			continue
		}
		counts := map[int64]int{}
		for start := 0; start < len(assignments[g.ID]); start += 200 {
			pipe := r.rdb.Pipeline()
			var commands []*redis.StringSliceCmd
			for _, a := range assignments[g.ID][start:min(start+200, len(assignments[g.ID]))] {
				commands = append(commands, pipe.ZRangeByScore(ctx, proxyActiveKey(a), &redis.ZRangeBy{Min: proxyActiveSince(time.Now()), Max: "+inf"}))
			}
			if _, err := pipe.Exec(ctx); err != nil {
				for i := range g.Nodes {
					g.Nodes[i].Active = -1
				}
				break
			}
			for _, cmd := range commands {
				for _, member := range cmd.Val() {
					counts[proxyLeaseNode(member)]++
				}
			}
			for i := range g.Nodes {
				g.Nodes[i].Active = counts[g.Nodes[i].ID]
			}
		}
	}
	return nil
}

func (r *proxyGroupStore) SaveGroup(ctx context.Context, g *service.ProxyGroup) error {
	var err error
	if g.ID == 0 {
		err = r.db.QueryRowContext(ctx, `INSERT INTO proxy_groups(name,notes,enabled)
 VALUES($1,$2,$3) RETURNING id,revision`, g.Name, g.Notes, g.Enabled).Scan(&g.ID, &g.Revision)
	} else {
		err = r.db.QueryRowContext(ctx, `UPDATE proxy_groups SET name=$2,notes=$3,enabled=$4,revision=revision+1
   WHERE id=$1 AND revision=$5 RETURNING revision`, g.ID, g.Name, g.Notes, g.Enabled, g.Revision).Scan(&g.Revision)
	}
	return proxyWriteError(err)
}

func proxyWriteError(err error) error {
	var pg *pq.Error
	if errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "23001") {
		return service.ErrProxyGroupInUse
	}
	if errors.Is(err, sql.ErrNoRows) || isUniqueConstraintViolation(err) {
		return service.ErrProxyGroupConflict
	}
	return err
}

func (r *proxyGroupStore) DeleteGroup(ctx context.Context, g, rev int64) error {
	return proxyWriteError(r.db.QueryRowContext(ctx, `DELETE FROM proxy_groups WHERE id=$1 AND revision=$2 RETURNING id`, g, rev).Scan(&g))
}

func (r *proxyGroupStore) Node(ctx context.Context, g, id int64) (*service.ProxyNode, error) {
	n, err := scanProxyNode(r.db.QueryRowContext(ctx, `SELECT `+proxyNodeFields+` FROM proxy_nodes n JOIN proxy_groups g ON g.id=n.group_id
 WHERE g.id=$1 AND n.id=$2`, g, id))
	return &n, proxyWriteError(err)
}

func (r *proxyGroupStore) editNodes(ctx context.Context, g, rev int64, edit func(*sql.Tx) error) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	err = tx.QueryRowContext(ctx, `UPDATE proxy_groups SET revision=revision+1 WHERE id=$1 AND revision=$2 RETURNING revision`, g, rev).Scan(&rev)
	if err != nil {
		return proxyWriteError(err)
	}
	if err := edit(tx); err != nil {
		return proxyWriteError(err)
	}
	return tx.Commit()
}

func (r *proxyGroupStore) SaveNodes(ctx context.Context, g, rev int64, nodes []service.ProxyNode) error {
	return r.editNodes(ctx, g, rev, func(tx *sql.Tx) error {
		for _, n := range nodes {
			args := []any{g, n.Name, n.Protocol, n.Host, n.Port, n.Username, n.Encrypted, n.Enabled}
			if n.ID == 0 {
				if _, err := tx.ExecContext(ctx, `INSERT INTO proxy_nodes(group_id,name,protocol,host,port,username,password_encrypted,enabled)
    VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, args...); err != nil {
					return err
				}
			} else {
				err := tx.QueryRowContext(ctx, `UPDATE proxy_nodes SET name=$2,protocol=$3,host=$4,port=$5,username=$6,password_encrypted=$7,enabled=$8
    WHERE group_id=$1 AND id=$9 RETURNING id`, append(args, n.ID)...).Scan(&n.ID)
				if err != nil {
					return err
				}
			}
		}
		return nil
	})
}

func (r *proxyGroupStore) RemoveNode(ctx context.Context, g, id, rev int64, reset bool) error {
	return r.editNodes(ctx, g, rev, func(tx *sql.Tx) error {
		if reset {
			// Do not let a stream started before this reset recreate a response alias.
			if err := tx.QueryRowContext(ctx, `UPDATE proxy_nodes SET binding_epoch=binding_epoch+1 WHERE group_id=$1 AND id=$2 RETURNING id`, g, id).Scan(&id); err != nil {
				return err
			}
			_, err := tx.ExecContext(ctx, `DELETE FROM proxy_bindings b USING proxy_nodes n WHERE b.node_id=n.id AND n.group_id=$1 AND n.id=$2`, g, id)
			return err
		}
		return tx.QueryRowContext(ctx, `DELETE FROM proxy_nodes WHERE group_id=$1 AND id=$2 RETURNING id`, g, id).Scan(&id)
	})
}

func (r *proxyGroupStore) Assignments(ctx context.Context, ids []int64) (map[int64]service.ProxyAssignment, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT a.id,COALESCE(e.group_id,0),a.platform=$2 AND a.type=$3
 FROM accounts a LEFT JOIN inference_exits e ON a.id=e.account_id
 WHERE a.id=ANY($1) AND a.deleted_at IS NULL`, pq.Array(ids), service.PlatformOpenAI, service.AccountTypeOAuth)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := map[int64]service.ProxyAssignment{}
	for rows.Next() {
		var id int64
		var a service.ProxyAssignment
		if err := rows.Scan(&id, &a.GroupID, &a.Supported); err != nil {
			return nil, err
		}
		result[id] = a
	}
	return result, rows.Err()
}

func (r *proxyGroupStore) Assign(ctx context.Context, ids []int64, g int64) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if g != 0 {
		err = tx.QueryRowContext(ctx, `SELECT g.id FROM proxy_groups g WHERE g.id=$1 AND g.enabled
 AND EXISTS(SELECT 1 FROM proxy_nodes n WHERE n.group_id=g.id AND n.enabled) FOR SHARE OF g`, g).Scan(&g)
		if err != nil {
			return translatePersistenceError(err, service.ErrProxyGroupInvalid, nil)
		}
	}
	// Lock the target accounts in the same order for overlapping bulk requests.
	rows, err := tx.QueryContext(ctx, `SELECT id FROM accounts WHERE id=ANY($1) AND deleted_at IS NULL AND ($2::bigint=0 OR (platform=$3 AND type=$4)) ORDER BY id FOR UPDATE`, pq.Array(ids), g, service.PlatformOpenAI, service.AccountTypeOAuth)
	if err != nil {
		return err
	}
	defer rows.Close()
	count := 0
	for rows.Next() {
		count++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count != len(ids) {
		return service.ErrProxyGroupInvalid
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM inference_exits WHERE account_id=ANY($1) AND group_id<>$2`, pq.Array(ids), g); err != nil {
		return err
	}
	if g != 0 {
		assignments := make([]string, len(ids))
		for i := range ids {
			assignments[i] = uuid.NewString()
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO inference_exits(group_id,account_id,assignment)
   SELECT $1,a.id,a.assignment FROM unnest($2::bigint[],$3::uuid[]) AS a(id,assignment)
   WHERE NOT EXISTS (SELECT 1 FROM inference_exits e WHERE e.account_id=a.id AND e.group_id=$1)`, g, pq.Array(ids), pq.Array(assignments))
		if err != nil {
			return proxyWriteError(err)
		}
	}
	return tx.Commit()
}

// AssignedNode resolves a control connection for an existing Live call.
// It cannot allocate a different node or advance the inference cursor.
func (r *proxyGroupStore) AssignedNode(ctx context.Context, accountID int64, assignment string, nodeID int64) (*service.ProxyNode, error) {
	n, err := scanProxyNode(r.db.QueryRowContext(ctx, `SELECT `+proxyNodeFields+`
 FROM inference_exits e JOIN proxy_groups g ON g.id=e.group_id
 JOIN proxy_nodes n ON n.group_id=g.id
 WHERE e.account_id=$1 AND e.assignment=$2 AND n.id=$3 AND g.enabled AND n.enabled`, accountID, assignment, nodeID))
	if err != nil {
		return nil, service.ErrInferenceExitUnavailable
	}
	return &n, nil
}

func (r *proxyGroupStore) Assigned(ctx context.Context, accountID int64) (bool, error) {
	var assigned bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM inference_exits WHERE account_id=$1)`, accountID).Scan(&assigned)
	return assigned, err
}
