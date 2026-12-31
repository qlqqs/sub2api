package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const proxyInferenceKey = "proxy.inference"

type proxyInference struct {
	user, caller int64
	identity     ProxyIdentity
	lease        *ProxyLease
	readFailed   atomic.Bool
}

func (i *proxyInference) digest(kind, id string) string {
	if i.caller <= 0 || id == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%s:%s", i.user, i.caller, kind, id))))
}

// Only explicit client identities are eligible. No prompt, content hash,
// generated cache key or per-message request ID participates in routing.
func newProxyInference(c *gin.Context, body []byte) *proxyInference {
	i := &proxyInference{}
	if c == nil {
		return i
	}
	key := getAPIKeyFromContext(c)
	if key != nil && key.ID > 0 {
		i.user, i.caller = key.UserID, key.ID
	}
	id := ExtractClientSessionID(c)
	if len(body) > 0 && body[0] != '-' {
		view := openAIRequestPayloadView(body)
		if id == "" {
			for _, field := range []string{"session_id", "conversation_id", "conversation.id", "conversation", "metadata.session_id"} {
				if v := view.Get(field); v.Type == gjson.String {
					id = sanitizeSessionID(v.String())
					if id != "" {
						break
					}
				}
			}
			if id == "" {
				id = sanitizeSessionID(extractClaudeCodeSessionIDFromPayload(body))
			}
		}
		if v := view.Get("previous_response_id"); v.Type == gjson.String && v.String() != "" {
			i.identity.Previous = i.digest("response", v.String())
			i.identity.UnverifiedPrevious = i.identity.Previous == ""
		}
	}
	i.identity.Session = i.digest("session", id)
	return i
}

func hasInferenceExit(c *gin.Context) bool {
	if c == nil {
		return false
	}
	raw, _ := c.Get(proxyInferenceKey)
	i, _ := raw.(*proxyInference)
	return i != nil && i.lease != nil
}

// Some protocol adapters replace a scanner error with a generic failover.
// Preserve the transport failure across those conversions.
func InferenceExitFailed(c *gin.Context, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrInferenceExitUnavailable) {
		return true
	}
	return hasInferenceExit(c) && proxyInferenceFrom(c).readFailed.Load()
}

func proxyInferenceFrom(c *gin.Context) *proxyInference {
	if c != nil {
		if raw, ok := c.Get(proxyInferenceKey); ok {
			if i, ok := raw.(*proxyInference); ok && i != nil {
				return i
			}
		}
	}
	return newProxyInference(c, nil)
}

func (s *OpenAIGatewayService) SetProxyGroups(groups *ProxyGroupService) {
	s.proxyGroups = groups
}

type inferenceNodeKey struct{}

// InferenceProxyNodeID marks native requests that require a dedicated account/node pool.
func InferenceProxyNodeID(ctx context.Context) int64 {
	id, _ := ctx.Value(inferenceNodeKey{}).(int64)
	return id
}

func (s *OpenAIGatewayService) captureProxyInference(c *gin.Context, account *Account, body []byte) {
	if s == nil || s.proxyGroups == nil || c == nil {
		return
	}
	// The same Gin context may be reused across account attempts.
	if !supportsInferenceExit(account) {
		c.Set(proxyInferenceKey, (*proxyInference)(nil))
		return
	}
	c.Set(proxyInferenceKey, newProxyInference(c, body))
}

// A native WS connection established before assignment cannot change its
// transport mid-session. Reject the next turn and let the client reconnect.
func (s *OpenAIGatewayService) checkNativeWSTurn(ctx context.Context, account *Account) error {
	if s.proxyGroups == nil || !supportsInferenceExit(account) {
		return nil
	}
	if assigned, err := s.proxyGroups.store.Assigned(ctx, account.ID); err != nil || assigned {
		return ErrInferenceExitUnavailable
	}
	return nil
}

func supportsInferenceExit(account *Account) bool {
	return account != nil && account.Platform == PlatformOpenAI && account.Type == AccountTypeOAuth
}

func (s *OpenAIGatewayService) rememberProxyResponse(c *gin.Context, responseID string) {
	if c == nil || responseID == "" || s == nil || s.proxyGroups == nil {
		return
	}
	i := proxyInferenceFrom(c)
	hash := i.digest("response", responseID)
	if i.lease == nil || hash == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.proxyGroups.store.BindResponse(ctx, i.lease.Assignment, hash, i.lease.Node.ID, i.lease.Node.BindingEpoch); err != nil {
		slog.Warn("inference proxy response binding failed", "node_id", i.lease.Node.ID)
	}
}

func (s *OpenAIGatewayService) doOpenAIInference(c *gin.Context, request *http.Request, proxyURL string, account *Account) (*http.Response, error) {
	return s.forwardInference(c, proxyInferenceFrom(c), request, proxyURL, account)
}

func (s *OpenAIGatewayService) forwardInference(c *gin.Context, inference *proxyInference, request *http.Request, proxyURL string, account *Account) (*http.Response, error) {
	if s.proxyGroups == nil || !supportsInferenceExit(account) {
		return s.doOpenAIUpstream(request, proxyURL, account)
	}
	ctx := request.Context()
	if inference.readFailed.Load() {
		if request.Body != nil {
			_ = request.Body.Close()
		}
		return nil, ErrInferenceExitUnavailable
	}
	lease, err := s.proxyGroups.store.Acquire(ctx, account.ID, inference.identity)
	if err != nil {
		if request.Body != nil {
			_ = request.Body.Close()
		}
		return nil, ErrInferenceExitUnavailable
	}
	if lease == nil {
		return s.doOpenAIUpstream(request, proxyURL, account)
	}
	inference.lease = lease
	if c != nil {
		c.Set(proxyInferenceKey, inference)
	}
	address, err := s.proxyGroups.nodeURL(lease.Node)
	if err != nil || address == "" || lease.Node.ID <= 0 || applyCodexRequestCompression(request, account) != nil {
		lease.Release()
		if request.Body != nil {
			_ = request.Body.Close()
		}
		return nil, ErrInferenceExitUnavailable
	}
	// A configured exit owns the entire attempt, including when a transport
	// plugin also covers this account. Never pass the node credentials to it.
	ctx = context.WithValue(WithHTTPUpstreamRedirectsDisabled(ctx), inferenceNodeKey{}, lease.Node.ID)
	resp, err := s.httpUpstream.Do(request.WithContext(ctx), address, account.ID, account.Concurrency)
	if err == nil && resp != nil && s.pluginManager != nil && ctx.Value(schedulingControlProbeKey{}) != true {
		s.pluginManager.control.Observe(account.ID, resp.StatusCode, nil)
	}
	return finishProxyRequest(ctx, resp, err, lease.Release, &inference.readFailed)
}

type proxyLeaseBody struct {
	io.ReadCloser
	release func()
	failed  *atomic.Bool
}

func finishProxyRequest(ctx context.Context, resp *http.Response, err error, release func(), failed *atomic.Bool) (*http.Response, error) {
	if err != nil || resp == nil || resp.Body == nil || resp.StatusCode == http.StatusProxyAuthRequired {
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		release()
		return nil, ErrInferenceExitUnavailable
	}
	once := sync.OnceFunc(release)
	stop := context.AfterFunc(ctx, once)
	resp.Body = &proxyLeaseBody{resp.Body, func() { stop(); once() }, failed}
	return resp, nil
}

func (b *proxyLeaseBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err != nil {
		b.release()
		if !errors.Is(err, io.EOF) {
			b.failed.Store(true)
			return n, ErrInferenceExitUnavailable
		}
	}
	return n, err
}

func (b *proxyLeaseBody) Close() error {
	defer b.release()
	return b.ReadCloser.Close()
}
