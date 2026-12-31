package repository

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestNativeProxyLoadAndRotation(t *testing.T) {
	mr := miniredis.RunT(t)
	r := &proxyGroupStore{rdb: redis.NewClient(&redis.Options{Addr: mr.Addr()})}
	defer r.rdb.Close()
	take := func(account string, bound, want int64) func() {
		t.Helper()
		got, release, err := r.lease(t.Context(), account, bound, []int64{1, 2, 3})
		require.NoError(t, err)
		require.Equal(t, want, got)
		return release
	}
	a1 := take("a", 0, 1)
	take("a", 0, 2)()
	take("b", 0, 1)()
	take("b", 0, 2)()
	take("a", 1, 1)()
	take("a", 0, 3)()
	take("a", 0, 2)()
	a1()
	a1()
	take("a", 0, 3)()
	take("a", 0, 1)()
	require.False(t, mr.Exists(proxyActiveKey("a")))
}

// Use a disposable schema and unique assignment UUIDs. No production dataset required.
func TestNativeProxyPostgresRedis(t *testing.T) {
	dsn, socket := os.Getenv("POOL_TEST_PG"), os.Getenv("POOL_TEST_REDIS")
	if dsn == "" || socket == "" {
		t.Skip("set POOL_TEST_PG and POOL_TEST_REDIS to run with local PostgreSQL and Redis")
	}
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	schema := pq.QuoteIdentifier(fmt.Sprintf("pool_%x", uuid.New().ID()))
	_, err = db.Exec("CREATE SCHEMA " + schema)
	require.NoError(t, err)
	defer db.Exec("DROP SCHEMA " + schema + " CASCADE")
	scoped, err := sql.Open("postgres", dsn+" search_path="+schema)
	require.NoError(t, err)
	defer scoped.Close()
	_, err = scoped.Exec(`CREATE TABLE accounts(id bigint primary key,platform text,type text,deleted_at timestamptz);
 INSERT INTO accounts VALUES (1,'openai','oauth',NULL),(2,'openai','oauth',NULL),(3,'openai','apikey',NULL);`)
	require.NoError(t, err)
	migration, err := os.ReadFile("../../migrations/255_proxy_groups.sql")
	require.NoError(t, err)
	for range 2 {
		_, err = scoped.Exec(string(migration))
		require.NoError(t, err)
	}
	redisClient := redis.NewClient(&redis.Options{Network: "unix", Addr: socket})
	defer redisClient.Close()
	r := &proxyGroupStore{scoped, redisClient}
	s := service.NewProxyGroupService(r, &AESEncryptor{key: make([]byte, 32)}, nil)
	ctx := t.Context()
	g := service.ProxyGroup{Name: "test", Enabled: true}
	require.NoError(t, s.SaveGroup(ctx, &g))
	input := func(port int) service.ProxyNodeInput {
		return service.ProxyNodeInput{ProxyNode: service.ProxyNode{Name: "node", Protocol: "http", Host: "127.0.0.1", Port: port, Username: "user", Enabled: true}, Password: "test-only-secret"}
	}
	require.ErrorIs(t, s.SaveNodes(ctx, g.ID, 1, []service.ProxyNodeInput{input(80), input(80)}), service.ErrProxyGroupConflict)
	require.NoError(t, s.SaveNodes(ctx, g.ID, 1, []service.ProxyNodeInput{input(80), input(81)}))
	require.ErrorIs(t, s.SaveNodes(ctx, g.ID, 1, []service.ProxyNodeInput{input(82)}), service.ErrProxyGroupConflict)
	require.ErrorIs(t, r.Assign(ctx, []int64{1, 3}, g.ID), service.ErrProxyGroupInvalid)
	empty, err := r.Acquire(ctx, 1, service.ProxyIdentity{})
	require.NoError(t, err)
	require.Nil(t, empty)
	require.Error(t, s.SetProxyAssignments(ctx, []int64{1, 3}, g.ID))
	require.NoError(t, s.SetProxyAssignments(ctx, []int64{1, 2}, g.ID))
	preview, err := s.ProxyAssignments(ctx, []int64{1, 2, 3})
	require.NoError(t, err)
	require.True(t, preview[1].Supported)
	require.Equal(t, g.ID, preview[2].GroupID)
	require.False(t, preview[3].Supported)
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			l, err := r.Acquire(ctx, 1, service.ProxyIdentity{Session: "A1"})
			if err != nil {
				t.Error(err)
				return
			}
			defer l.Release()
			if l.Node.Port != 80 {
				t.Error("same session migrated")
			}
		})
	}
	wg.Wait()
	take := func(a int64, session string, port int) *service.ProxyLease {
		t.Helper()
		l, err := r.Acquire(ctx, a, service.ProxyIdentity{Session: session})
		require.NoError(t, err)
		require.Equal(t, port, l.Node.Port)
		t.Cleanup(l.Release)
		return l
	}
	first := take(1, "A1", 80)
	liveNode, err := r.AssignedNode(ctx, 1, first.Assignment, first.Node.ID)
	require.NoError(t, err)
	require.Equal(t, first.Node.ID, liveNode.ID)
	_, err = r.AssignedNode(ctx, 2, first.Assignment, first.Node.ID)
	require.ErrorIs(t, err, service.ErrInferenceExitUnavailable)
	take(2, "B1", 80).Release()
	take(1, "A2", 81).Release()
	take(2, "B2", 81).Release()
	require.NoError(t, r.BindResponse(ctx, first.Assignment, "response", first.Node.ID, first.Node.BindingEpoch))
	l, err := r.Acquire(ctx, 1, service.ProxyIdentity{Previous: "response"})
	require.NoError(t, err)
	require.Equal(t, first.Node.ID, l.Node.ID)
	l.Release()
	_, err = r.Acquire(ctx, 2, service.ProxyIdentity{Previous: "response"})
	require.ErrorIs(t, err, service.ErrInferenceExitUnavailable)
	list, err := s.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Len(t, list[0].Nodes, 2)
	n := list[0].Nodes[0]
	require.Equal(t, 1, n.Active)
	require.True(t, n.HasPassword)
	encoded, _ := json.Marshal(list)
	require.NotContains(t, string(encoded), "test-only-secret")
	require.NotContains(t, string(encoded), first.Node.Encrypted)
	first.Release()
	// A switch replaces the assignment and cannot reuse an earlier response.
	other := service.ProxyGroup{Name: "other", Enabled: true}
	require.NoError(t, s.SaveGroup(ctx, &other))
	require.NoError(t, s.SaveNodes(ctx, other.ID, 1, []service.ProxyNodeInput{input(88)}))
	require.NoError(t, r.Assign(ctx, []int64{2}, other.ID))
	switched := take(2, "B1", 88)
	require.NoError(t, r.BindResponse(ctx, switched.Assignment, "old", switched.Node.ID, switched.Node.BindingEpoch))
	switched.Release()
	require.NoError(t, r.Assign(ctx, []int64{2}, g.ID))
	_, err = r.Acquire(ctx, 2, service.ProxyIdentity{Previous: "old"})
	require.ErrorIs(t, err, service.ErrInferenceExitUnavailable)
	_, err = r.Acquire(ctx, 2, service.ProxyIdentity{UnverifiedPrevious: true})
	require.ErrorIs(t, err, service.ErrInferenceExitUnavailable)
	require.NoError(t, s.DeleteGroup(ctx, other.ID, 2))
	// A disabled group or unavailable Redis must fail closed.
	_, err = scoped.Exec("UPDATE proxy_groups SET enabled=false WHERE id=$1", g.ID)
	require.NoError(t, err)
	_, err = r.Acquire(ctx, 1, service.ProxyIdentity{Session: "A1"})
	require.ErrorIs(t, err, service.ErrInferenceExitUnavailable)
	_, err = scoped.Exec("UPDATE proxy_groups SET enabled=true WHERE id=$1", g.ID)
	require.NoError(t, err)
	closedClient := redis.NewClient(&redis.Options{Network: "unix", Addr: socket})
	require.NoError(t, closedClient.Close())
	unavailable := &proxyGroupStore{scoped, closedClient}
	_, err = unavailable.Acquire(ctx, 1, service.ProxyIdentity{Session: "A1"})
	require.Error(t, err)
	changed := n
	changed.Host = "other.test"
	require.Error(t, s.SaveNodes(ctx, g.ID, 2, []service.ProxyNodeInput{{ProxyNode: changed}}))

	require.NoError(t, r.Assign(ctx, []int64{1}, g.ID))
	n.Enabled = false
	require.NoError(t, s.SaveNodes(ctx, g.ID, 2, []service.ProxyNodeInput{{ProxyNode: n}}))
	_, err = r.Acquire(ctx, 1, service.ProxyIdentity{Session: "A1"})
	require.ErrorIs(t, err, service.ErrInferenceExitUnavailable)
	_, err = r.AssignedNode(ctx, 1, first.Assignment, first.Node.ID)
	require.ErrorIs(t, err, service.ErrInferenceExitUnavailable)
	take(1, "", 81).Release()
	require.ErrorIs(t, s.RemoveNode(ctx, g.ID, n.ID, 3, false), service.ErrProxyGroupInUse)
	n.Enabled = true
	require.NoError(t, s.SaveNodes(ctx, g.ID, 3, []service.ProxyNodeInput{{ProxyNode: n}}))
	restored := take(1, "A1", 80)
	require.Equal(t, first.Node.Encrypted, restored.Node.Encrypted)
	restored.Release()
	require.ErrorIs(t, s.DeleteGroup(ctx, g.ID, 4), service.ErrProxyGroupInUse)
	require.NoError(t, s.RemoveNode(ctx, g.ID, n.ID, 4, true))
	require.NoError(t, r.BindResponse(ctx, first.Assignment, "late", first.Node.ID, first.Node.BindingEpoch))
	_, err = r.Acquire(ctx, 1, service.ProxyIdentity{Previous: "late"})
	require.ErrorIs(t, err, service.ErrInferenceExitUnavailable)
	require.NoError(t, s.RemoveNode(ctx, g.ID, n.ID, 5, false))
	require.NoError(t, r.Assign(ctx, []int64{1, 2}, 0))
	require.NoError(t, s.DeleteGroup(ctx, g.ID, 6))
	t.Run("OAuth CONNECT authentication failure", func(t *testing.T) { checkNativeProxyConnect(t, s) })
}

func TestNativeProxyPoolIsolation(t *testing.T) {
	s := NewHTTPUpstream(nil).(*httpUpstreamService)
	get := func(account, node int64, address string) *upstreamClientEntry {
		t.Helper()
		entry, err := s.getClientEntryForNode(address, account, 4, service.HTTPUpstreamProfileOpenAI, false, true, node)
		require.NoError(t, err)
		return entry
	}
	const original = "http://user:first@node.test:8080"
	a := get(1, 1, original)
	b := get(1, 2, original)
	require.NotSame(t, a, b)
	require.NotSame(t, a, get(2, 1, original))
	require.NotSame(t, a, get(1, 0, original))
	require.Same(t, a, get(1, 1, original))
	require.NotSame(t, a, get(1, 1, "http://user:second@node.test:8080"))
	require.Same(t, b, get(1, 2, original))
	_, err := s.getClientEntryForNode("", 1, 4, service.HTTPUpstreamProfileOpenAI, false, true, 1)
	require.ErrorIs(t, err, service.ErrInferenceExitUnavailable)
}

// Keep the destination local while preserving the production HTTPS CONNECT
// transport, request context, account concurrency and selected proxy.
type localProxyConnectUpstream struct{ service.HTTPUpstream }

func (u localProxyConnectUpstream) Do(req *http.Request, address string, id int64, concurrency int) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Host = "127.0.0.1:1"
	return u.HTTPUpstream.Do(req, address, id, concurrency)
}

func checkNativeProxyConnect(t *testing.T, groups *service.ProxyGroupService) {
	var attempts, fallback atomic.Int32
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		if r.Method != http.MethodConnect || r.Header.Get("Proxy-Authorization") == "" {
			t.Error("expected an authenticated CONNECT")
		}
		w.WriteHeader(http.StatusProxyAuthRequired)
	}))
	defer node.Close()
	original := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallback.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer original.Close()
	ctx := t.Context()
	group := &service.ProxyGroup{Name: "integration", Enabled: true}
	require.NoError(t, groups.SaveGroup(ctx, group))
	input := func(server *httptest.Server) service.ProxyNodeInput {
		return service.ProxyNodeInput{ProxyNode: service.ProxyNode{Name: "node", Host: "127.0.0.1", Port: server.Listener.Addr().(*net.TCPAddr).Port, Protocol: "http", Username: "test", Enabled: true}, Password: "test-only"}
	}
	require.NoError(t, groups.SaveNodes(ctx, group.ID, group.Revision, []service.ProxyNodeInput{input(node), input(original)}))
	require.NoError(t, groups.SetProxyAssignments(ctx, []int64{1}, group.ID))
	cfg := &config.Config{}
	cfg.Security.URLAllowlist.AllowPrivateHosts = true
	upstream := localProxyConnectUpstream{NewHTTPUpstream(cfg)}
	gateway := service.NewOpenAIGatewayService(nil, nil, nil, nil, nil, nil, nil, cfg, nil, nil, nil, nil, nil, upstream, &service.DeferredService{}, nil, nil, nil, nil, nil, nil, nil)
	gateway.SetProxyGroups(groups)
	proxyID := int64(12)
	account := &service.Account{ID: 1, Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Concurrency: 2,
		ProxyID: &proxyID, Proxy: &service.Proxy{Protocol: "http", Host: "127.0.0.1", Port: input(original).Port},
		Credentials: map[string]any{"access_token": "test", "chatgpt_account_id": "test"}}
	const body = `{"model":"gpt-5.4","stream":true,"instructions":"test","input":[{"role":"user","content":"hello"}]}`
	for i := 1; i <= 2; i++ {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
		c.Request.Header.Set("session_id", "pinned")
		c.Set("api_key", &service.APIKey{ID: 5, UserID: 4})
		_, err := gateway.Forward(ctx, c, account, []byte(body))
		require.ErrorIs(t, err, service.ErrInferenceExitUnavailable)
		require.EqualValues(t, i, attempts.Load())
		require.Zero(t, fallback.Load())
	}
	list, err := groups.List(ctx)
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, 1, list[0].Nodes[0].Bindings)
	require.Zero(t, list[0].Nodes[0].Active)
}
