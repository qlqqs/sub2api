package repository

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Both keys share one assignment's hash slot. Only outstanding requests are
// counted. Bindings and response aliases live in PostgreSQL, outside the lease.
const proxyLeaseTTL = 3 * time.Minute

func proxyActiveKey(assignment string) string { return "inference:proxy:{" + assignment + "}:active" }
func proxyActiveSince(now time.Time) string   { return "(" + strconv.FormatInt(now.Unix(), 10) }
func proxyLeaseNode(member string) int64 {
	id, _, _ := strings.Cut(member, ":")
	node, _ := strconv.ParseInt(id, 10, 64)
	return node
}

var acquireProxyLease = redis.NewScript(`
local now=tonumber(redis.call("TIME")[1])
redis.call("ZREMRANGEBYSCORE",KEYS[1],"-inf",now)
local chosen=ARGV[1]
if chosen=="0" then
 local loads={}
 for _,item in ipairs(redis.call("ZRANGE",KEYS[1],0,-1)) do
  local id=string.match(item,"^(%d+):")
  loads[id]=(loads[id] or 0)+1
 end
 local last=redis.call("GET",KEYS[2])
 local cursor=0
 local count=#ARGV-3
 for i=1,count do
  if ARGV[i+3]==last then cursor=i end
 end
 local minimum=nil
 for i=0,count-1 do
  local id=ARGV[4+(cursor+i)%count]
  local load=loads[id] or 0
  if not minimum or load<minimum then minimum,chosen=load,id end
 end
 redis.call("SET",KEYS[2],chosen,"EX",2592000)
end
local member=chosen..":"..ARGV[2]
redis.call("ZADD",KEYS[1],now+tonumber(ARGV[3]),member)
redis.call("EXPIRE",KEYS[1],ARGV[3])
return member
`)

var renewProxyLease = redis.NewScript(`
local now=tonumber(redis.call("TIME")[1])
redis.call("ZADD",KEYS[1],"XX",now+tonumber(ARGV[2]),ARGV[1])
redis.call("EXPIRE",KEYS[1],ARGV[2])
return 1
`)

func (r *proxyGroupStore) lease(ctx context.Context, assignment string, bound int64, nodes []int64) (int64, func(), error) {
	key := proxyActiveKey(assignment)
	ttl := int(proxyLeaseTTL / time.Second)
	args := []any{bound, uuid.NewString(), ttl}
	for _, id := range nodes {
		args = append(args, id)
	}
	member, err := acquireProxyLease.Run(ctx, r.rdb, []string{key, key + ":cursor"}, args...).Text()
	if err != nil {
		return 0, nil, err
	}
	done := make(chan struct{})
	go func() {
		ticker := time.NewTicker(proxyLeaseTTL / 3)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				renewCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				_ = renewProxyLease.Run(renewCtx, r.rdb, []string{key}, member, ttl).Err()
				cancel()
			}
		}
	}()
	release := sync.OnceFunc(func() {
		close(done)
		releaseCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = r.rdb.ZRem(releaseCtx, key, member).Err()
	})
	return proxyLeaseNode(member), release, nil
}

func (r *proxyGroupStore) Acquire(ctx context.Context, account int64, identity service.ProxyIdentity) (*service.ProxyLease, error) {
	// One indexed query for unconfigured accounts. A concurrent switch replaces
	// the assignment row. Once configured, losing that row while waiting on the
	// lock must fail closed rather than looking like an unassigned account.
	assigned, err := r.Assigned(ctx, account)
	if err != nil || !assigned {
		return nil, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var assignment string
	var group int64
	var enabled bool
	// Serialize first requests only until the binding commits, never during I/O
	// to the upstream. Changes to nodes first lock the same group for update.
	err = tx.QueryRowContext(ctx, `SELECT e.assignment,g.id,g.enabled
 FROM inference_exits e JOIN proxy_groups g ON g.id=e.group_id
 WHERE e.account_id=$1 FOR UPDATE OF e FOR SHARE OF g`, account).Scan(&assignment, &group, &enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrInferenceExitUnavailable
	}
	if err != nil {
		return nil, err
	}
	if !enabled || identity.UnverifiedPrevious {
		return nil, service.ErrInferenceExitUnavailable
	}
	var bound int64
	for _, hash := range []string{identity.Previous, identity.Session} {
		if hash == "" {
			continue
		}
		var node int64
		err = tx.QueryRowContext(ctx, `SELECT node_id FROM proxy_bindings WHERE assignment=$1 AND identity_hash=$2`, assignment, hash).Scan(&node)
		if errors.Is(err, sql.ErrNoRows) && hash != identity.Previous {
			continue
		}
		if err != nil || (bound != 0 && node != bound) {
			return nil, service.ErrInferenceExitUnavailable
		}
		bound = node
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM proxy_nodes WHERE group_id=$1 AND enabled AND ($2::bigint=0 OR id=$2) ORDER BY id`, group, bound)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var nodes []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		nodes = append(nodes, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(nodes) == 0 {
		return nil, service.ErrInferenceExitUnavailable
	}
	selected, release, err := r.lease(ctx, assignment, bound, nodes)
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			release()
		}
	}()
	n, err := scanProxyNode(tx.QueryRowContext(ctx, `SELECT `+proxyNodeFields+` FROM proxy_nodes n WHERE group_id=$1 AND id=$2 AND enabled`, group, selected))
	if err != nil {
		return nil, err
	}
	if identity.Session != "" {
		_, err = tx.ExecContext(ctx, `INSERT INTO proxy_bindings(assignment,identity_hash,node_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, assignment, identity.Session, selected)
		if err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	keep = true
	return &service.ProxyLease{Node: n, Assignment: assignment, Release: release}, nil
}

func (r *proxyGroupStore) BindResponse(ctx context.Context, assignment, hash string, node, epoch int64) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO proxy_bindings(assignment,identity_hash,node_id)
 SELECT e.assignment,$2,n.id FROM inference_exits e JOIN proxy_nodes n ON n.group_id=e.group_id
 WHERE e.assignment=$1 AND n.id=$3 AND n.binding_epoch=$4 FOR SHARE OF n ON CONFLICT DO NOTHING`, assignment, hash, node, epoch)
	return err
}
