package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestNativeProxyIdentities(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	require.True(t, newProxyInference(c, []byte(`{"previous_response_id":"resp_1"}`)).identity.UnverifiedPrevious)
	c.Set("api_key", &APIKey{ID: 7, UserID: 8})
	c.Request.Header.Set("X-Request-ID", "request")
	i := newProxyInference(c, []byte(`{"input":"hello","prompt_cache_key":"cache","metadata":{"user_id":"user"}}`))
	require.Empty(t, i.identity)
	c.Request.Header.Set("session_id", "session-a")
	h := newProxyInference(c, nil)
	require.Len(t, h.identity.Session, 64)
	c.Request.Header.Del("session_id")
	for _, raw := range []string{`{"session_id":"session-a"}`, `{"conversation":{"id":"session-a"}}`, `{"type":"response.create","response":{"conversation_id":"session-a"}}`} {
		require.Equal(t, h.identity, newProxyInference(c, []byte(raw)).identity)
	}
	prev := newProxyInference(c, []byte(`{"previous_response_id":"session-a"}`))
	require.Equal(t, h.digest("response", "session-a"), prev.identity.Previous)
	require.NotEqual(t, h.identity.Session, prev.identity.Previous)
	for _, key := range []*APIKey{{ID: 8, UserID: 8}, {ID: 7, UserID: 9}} {
		c.Set("api_key", key)
		require.NotEqual(t, prev.identity, newProxyInference(c, []byte(`{"previous_response_id":"session-a"}`)).identity)
	}
}

type proxyTestStore struct {
	ProxyGroupStore
	node     ProxyNode
	releases atomic.Int32
	response string
	calls    int
}

func (p *proxyTestStore) Acquire(_ context.Context, account int64, identity ProxyIdentity) (*ProxyLease, error) {
	p.calls++
	if account != 5 || identity.Session == "" {
		return nil, ErrInferenceExitUnavailable
	}
	return &ProxyLease{Node: p.node, Assignment: "account-5", Release: func() { p.releases.Add(1) }}, nil
}
func (p *proxyTestStore) BindResponse(_ context.Context, a, id string, n, epoch int64) error {
	if a != "account-5" || n != p.node.ID {
		return errors.New("unexpected assignment")
	}
	p.response = id
	return nil
}

// The external test supplies the production HTTP upstream without importing
// repository from the service package.
func CheckNativeProxyNetworkPath(t *testing.T, upstreamHTTP HTTPUpstream) {
	const payload = `{"model":"fixture","prompt_cache_key":"keep","tools":[],"input":"unchanged"}`
	var upstreamHits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upstreamHits.Add(1)
		data, _ := io.ReadAll(r.Body)
		if string(data) != payload || r.Header.Get("session_id") != "session-a" {
			t.Error("request changed")
		}
		_, _ = io.WriteString(w, r.Header.Get("X-Test-Exit"))
	}))
	defer upstream.Close()
	makeExit := func(label string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.RequestURI = ""
			r.Header.Set("X-Test-Exit", label)
			if r.URL.String() != upstream.URL+"/v1/responses" {
				t.Error("unexpected target")
				w.WriteHeader(400)
				return
			}
			transport := &http.Transport{DisableKeepAlives: true}
			resp, err := transport.RoundTrip(r)
			if err != nil {
				t.Error(err)
				w.WriteHeader(502)
				return
			}
			defer resp.Body.Close()
			_, _ = io.Copy(w, resp.Body)
		}))
	}
	a, b := makeExit("A"), makeExit("B")
	defer a.Close()
	defer b.Close()
	store := &proxyTestStore{}
	gateway := &OpenAIGatewayService{httpUpstream: upstreamHTTP}
	gateway.SetProxyGroups(NewProxyGroupService(store, nil, nil))
	account := &Account{ID: 5, Concurrency: 4, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	c.Request.Header.Set("session_id", "session-a")
	c.Set("api_key", &APIKey{ID: 7, UserID: 8})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	request := func() *http.Request {
		req, err := http.NewRequestWithContext(ctx, "POST", upstream.URL+"/v1/responses", strings.NewReader(payload))
		require.NoError(t, err)
		req.Header = c.Request.Header.Clone()
		return req
	}
	selectNode := func(id int64, exit *httptest.Server) {
		u, err := url.Parse(exit.URL)
		require.NoError(t, err)
		port, _ := strconv.Atoi(u.Port())
		store.node = ProxyNode{ID: id, Protocol: "http", Host: u.Hostname(), Port: port}
		gateway.captureProxyInference(c, account, []byte(payload))
	}
	read := func(resp *http.Response, err error) string {
		require.NoError(t, err)
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		return string(data)
	}
	selectNode(1, a)
	require.Equal(t, "A", read(gateway.doOpenAIInference(c, request(), b.URL, account)))
	gateway.rememberProxyResponse(c, "resp_1")
	require.Equal(t, proxyInferenceFrom(c).digest("response", "resp_1"), store.response)
	// Ordinary non-inference traffic still uses the account proxy.
	require.Equal(t, "B", read(gateway.doOpenAIUpstream(request(), b.URL, account)))
	require.Equal(t, 1, store.calls)
	selectNode(2, b)
	require.Equal(t, "B", read(gateway.doOpenAIInference(c, request(), a.URL, account)))
	selectNode(1, a)
	a.Close()
	resp, err := gateway.doOpenAIInference(c, request(), b.URL, account)
	require.Nil(t, resp)
	require.ErrorIs(t, err, ErrInferenceExitUnavailable)
	require.ErrorIs(t, gateway.handleOpenAIUpstreamTransportError(ctx, c, account, err, false), ErrInferenceExitUnavailable)
	require.False(t, gateway.shouldFailoverLiveCreateError(account, err))
	require.EqualValues(t, 3, upstreamHits.Load())

	require.EqualValues(t, 3, store.releases.Load())
	// A configured group takes precedence over even an unavailable plugin.
	manager := &PluginManager{}
	manager.route.Store(&pluginRoute{pluginID: 11, rolloutPercent: 100, unavailable: "offline"})
	gateway.SetPluginManager(manager)
	selectNode(1, b)
	require.Equal(t, "B", read(gateway.doOpenAIInference(c, request(), a.URL, account)))
	require.EqualValues(t, 4, upstreamHits.Load())
	// A redirect must not replay the request against another URL.
	var redirects atomic.Int32
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirects.Add(1)
		http.Redirect(w, r, upstream.URL+"/other", http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	selectNode(1, redirect)
	resp, err = gateway.doOpenAIInference(c, request(), b.URL, account)
	require.NoError(t, err)
	require.Equal(t, 307, resp.StatusCode)
	resp.Body.Close()
	require.EqualValues(t, 1, redirects.Load())
	require.EqualValues(t, 4, upstreamHits.Load())
}

func TestNativeProxyLeaseLifecycle(t *testing.T) {
	for _, name := range []string{"cancel", "read", "close", "407", "429", "interrupted"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var released atomic.Int32
			var failed atomic.Bool
			resp := &http.Response{Body: io.NopCloser(strings.NewReader("ok")), StatusCode: 200}
			if name == "407" {
				resp.StatusCode = 407
			}
			if name == "429" {
				resp.StatusCode = 429
			}
			if name == "interrupted" {
				r, w := io.Pipe()
				_ = w.CloseWithError(io.ErrUnexpectedEOF)
				resp.Body = r
			}
			got, err := finishProxyRequest(ctx, resp, nil, func() { released.Add(1) }, &failed)
			if name == "407" {
				require.ErrorIs(t, err, ErrInferenceExitUnavailable)
				require.Nil(t, got)
			} else {
				require.NoError(t, err)
				require.Same(t, resp, got)
				require.Zero(t, released.Load())
				switch name {
				case "cancel":
					cancel()
					require.Eventually(t, func() bool { return released.Load() == 1 }, time.Second, time.Millisecond)
				case "read", "interrupted":
					_, err = io.ReadAll(got.Body)
					if name == "interrupted" {
						require.ErrorIs(t, err, ErrInferenceExitUnavailable)
						require.True(t, failed.Load())
					} else {
						require.NoError(t, err)
					}
					require.EqualValues(t, 1, released.Load())
				}
				_ = got.Body.Close()
				_ = got.Body.Close()
			}
			require.EqualValues(t, 1, released.Load())
		})
	}
}

func TestNativeProxyWSBridgeRejectsInvalidNode(t *testing.T) {
	store := &proxyTestStore{}

	gateway := &OpenAIGatewayService{proxyGroups: NewProxyGroupService(store, nil, nil), cfg: &config.Config{}, httpUpstream: &httpUpstreamRecorder{}}
	account := &Account{ID: 5, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 4}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("GET", "/v1/responses", nil)
	c.Set("api_key", &APIKey{ID: 1, UserID: 2})
	payload := []byte(`{"type":"response.create","model":"gpt-5","input":"hello","stream":true,"conversation_id":"A"}`)
	for _, turn := range []int{1, 2} {
		var frames []string
		gateway.captureProxyInference(c, account, payload)
		_, err := gateway.proxyOpenAIWSHTTPBridgeTurn(t.Context(), c, account, "test-token", payload, len(payload), "gpt-5", "", "", "", "", turn, nil, func(frame []byte) error { frames = append(frames, string(frame)); return nil })
		require.ErrorIs(t, err, ErrInferenceExitUnavailable)
		require.Len(t, frames, 1)
		require.Contains(t, frames[0], `"code":"inference_exit_unavailable"`)
		require.Contains(t, frames[0], `"status":503`)
	}
	require.Equal(t, 2, store.calls)
}

func TestNativeProxySSETruncationStopsFailover(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", nil)
	c.Set(proxyInferenceKey, &proxyInference{lease: &ProxyLease{}})
	gateway := &OpenAIGatewayService{cfg: &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}}}
	account := &Account{ID: 5, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
	resp := &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}
	_, err := gateway.handleStreamingResponse(t.Context(), resp, c, account, time.Now(), "gpt-5", "gpt-5")
	require.ErrorIs(t, err, ErrInferenceExitUnavailable)
	var fo *UpstreamFailoverError
	require.False(t, errors.As(err, &fo))
}

type liveProxyTestStore struct {
	ProxyGroupStore
	node ProxyNode
}

func (s *liveProxyTestStore) Acquire(_ context.Context, _ int64, _ ProxyIdentity) (*ProxyLease, error) {
	return &ProxyLease{Assignment: "assignment", Node: s.node, Release: func() {}}, nil
}
func (s *liveProxyTestStore) AssignedNode(_ context.Context, account int64, assignment string, id int64) (*ProxyNode, error) {
	if account != 5 || assignment != "assignment" || id != s.node.ID || !s.node.Enabled {
		return nil, ErrInferenceExitUnavailable
	}
	return &s.node, nil
}
func TestNativeProxyLiveSideband(t *testing.T) {
	store := &liveProxyTestStore{node: ProxyNode{ID: 3, Protocol: "http", Host: "proxy.test", Port: 8080, Enabled: true}}
	upstream := &liveHTTPUpstreamStub{}
	gateway := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream, proxyGroups: NewProxyGroupService(store, nil, nil)}
	account := &Account{ID: 5, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Credentials: map[string]any{"access_token": "test", "chatgpt_account_id": "test"}}
	created, err := gateway.createUpstreamLiveCall(t.Context(), account, &LiveCallRequest{SDP: "v=offer", Session: []byte(`{"model":"gpt-live-test"}`)}, "test")
	require.NoError(t, err)
	require.Equal(t, store.node.ID, InferenceProxyNodeID(upstream.request.Context()))
	record := &LiveCallRecord{ProxyAssignment: created.proxyAssignment, ProxyNodeID: created.proxyNodeID}
	address, err := gateway.liveSidebandProxy(t.Context(), record, account)
	require.NoError(t, err)
	require.Equal(t, "http://proxy.test:8080", address)
	store.node.Enabled = false
	_, err = gateway.liveSidebandProxy(t.Context(), record, account)
	require.ErrorIs(t, err, ErrInferenceExitUnavailable)
}

func (s *proxyTestStore) Assigned(_ context.Context, id int64) (bool, error) { return id == 5, nil }

func TestNativeProxyForcesWSBridgeWithoutPlugin(t *testing.T) {
	cfg := &config.Config{}
	cfg.Gateway.OpenAIWS.Enabled = true
	cfg.Gateway.OpenAIWS.OAuthEnabled = true
	cfg.Gateway.OpenAIWS.ResponsesWebsocketsV2 = true
	cfg.Gateway.OpenAIWS.ModeRouterV2Enabled = true
	cfg.Gateway.OpenAIWS.IngressModeDefault = OpenAIWSIngressModePassthrough
	store := &proxyTestStore{node: ProxyNode{ID: 1, Protocol: "http", Host: "node.test", Port: 8080, Enabled: true}}
	upstream := &httpUpstreamRecorder{resp: &http.Response{StatusCode: http.StatusProxyAuthRequired, Header: make(http.Header), Body: http.NoBody}}
	gateway := &OpenAIGatewayService{cfg: cfg, cache: &stubGatewayCache{}, httpUpstream: upstream, openaiWSResolver: NewOpenAIWSProtocolResolver(cfg), toolCorrector: NewCodexToolCorrector(), proxyGroups: NewProxyGroupService(store, nil, nil)}
	account := &Account{ID: 5, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Concurrency: 1, Credentials: map[string]any{"chatgpt_account_id": "test"}}
	require.NoError(t, gateway.checkNativeWSTurn(t.Context(), &Account{ID: 6, Platform: PlatformOpenAI, Type: AccountTypeOAuth}))
	require.ErrorIs(t, gateway.checkNativeWSTurn(t.Context(), account), ErrInferenceExitUnavailable)
	done := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := coderws.Accept(w, r, nil)
		if err != nil {
			done <- err
			return
		}
		defer conn.CloseNow()
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = r
		c.Set("api_key", &APIKey{ID: 7, UserID: 8})
		payload := []byte(`{"type":"response.create","model":"gpt-5","input":"hello","stream":true,"conversation_id":"A"}`)
		done <- gateway.ProxyResponsesWebSocketFromClient(r.Context(), c, conn, account, "test-token", payload, nil)
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	client, _, err := coderws.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/v1/responses", nil)
	require.NoError(t, err)
	defer client.CloseNow()
	_, frame, readErr := client.Read(ctx)
	select {
	case err = <-done:
		require.ErrorIs(t, err, ErrInferenceExitUnavailable)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	require.NoError(t, readErr)
	require.Contains(t, string(frame), `"code":"inference_exit_unavailable"`)
	require.Equal(t, "http://node.test:8080", upstream.lastProxyURL)
	require.Len(t, upstream.requests, 1)
	require.EqualValues(t, 1, store.releases.Load())
}
