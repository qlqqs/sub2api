package service

import (
	"context"
	"github.com/Wei-Shaw/sub2api/internal/oauthimport"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestAutoReloginRetryPolicy(t *testing.T) {
	for _, reason := range []string{"proxy_connection_failed", "auth_navigation_timeout", "auth_navigation_failed", "browser_launch_failed", "timeout", "auth_http_error"} {
		for retries := 0; retries < AutoReloginMaxRetries; retries++ {
			for range 50 {
				delay := AutoReloginRetryDelay(reason, 503, retries)
				require.GreaterOrEqual(t, delay, 10*time.Second)
				require.LessOrEqual(t, delay, 30*time.Second)
			}
		}
		require.Zero(t, AutoReloginRetryDelay(reason, 503, 2))
	}
	for _, reason := range []string{"captcha_required", "manual_required", "login_rejected", "mail_timeout", "mail_unavailable", "mail_poll_unavailable", "workspace_required", "proxy_changed", "proxy_unavailable", "credentials_missing", "configuration_changed", "token_exchange_failed", "account_mismatch", "worker_protocol_error", "interrupted", "browser_failed", "unknown"} {
		require.Zero(t, AutoReloginRetryDelay(reason, 503, 0), reason)
	}
	for _, status := range []int{0, 200, 400, 401, 403, 404, 600} {
		require.Zero(t, AutoReloginRetryDelay("auth_http_error", status, 0))
	}
	for _, status := range []int{408, 429, 500, 502, 503, 504} {
		require.Positive(t, AutoReloginRetryDelay("auth_http_error", status, 0))
	}
	for range 50 {
		delay := autoReloginStartDelay()
		require.GreaterOrEqual(t, delay, 2*time.Second)
		require.LessOrEqual(t, delay, 8*time.Second)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, waitAutoRelogin(ctx, time.Hour), context.Canceled)
}

func TestAutoReloginRetriesExactlyTwice(t *testing.T) {
	s, store, tokens, _, _ := reloginFixture(t)
	calls := 0
	var delays []time.Duration
	s.wait = func(_ context.Context, delay time.Duration) error { delays = append(delays, delay); return nil }
	s.authorize = func(context.Context, oauthimport.BrowserInput) oauthimport.BrowserResult {
		calls++
		return oauthimport.BrowserResult{Status: "browser_failed", Reason: "proxy_connection_failed"}
	}
	s.tick(t.Context(), true)
	require.Zero(t, calls, "retry polling does not start ordinary candidates")
	s.Tick(t.Context())
	require.Equal(t, 1, calls)
	require.Equal(t, "retry_wait", store.cfg.State)
	require.Zero(t, store.cfg.RetryCount)
	for expected := 1; expected <= 2; expected++ {
		s.tick(t.Context(), true)
		require.Equal(t, expected, calls, "not due yet")
		due := time.Now().Add(-time.Second)
		store.cfg.NextRetryAt = &due
		s.tick(t.Context(), true)
		require.Equal(t, expected+1, calls)
		require.Equal(t, expected, store.cfg.RetryCount)
	}
	require.Equal(t, "blocked", store.cfg.State)
	require.Nil(t, store.cfg.NextRetryAt)
	for range 5 {
		s.Tick(t.Context())
		s.tick(t.Context(), true)
	}
	require.Equal(t, 3, calls)
	require.Zero(t, tokens.calls)
	require.Len(t, delays, 3)
	require.Positive(t, delays[0])
	require.Zero(t, delays[1])
	require.Zero(t, delays[2])
}

func TestAutoReloginRetrySuccessThenNewIncident(t *testing.T) {
	s, store, tokens, _, _ := reloginFixture(t)
	original := s.authorize
	s.authorize = func(context.Context, oauthimport.BrowserInput) oauthimport.BrowserResult {
		return oauthimport.BrowserResult{Status: "browser_failed", Reason: "auth_http_error", HTTPStatus: 503}
	}
	s.Tick(t.Context())
	require.Equal(t, "retry_wait", store.cfg.State)
	due := time.Now().Add(-time.Second)
	store.cfg.NextRetryAt = &due
	s.authorize = original
	s.tick(t.Context(), true)
	require.Equal(t, "succeeded", store.cfg.State)
	require.Equal(t, 1, tokens.calls)
	require.Equal(t, 1, store.cfg.RetryCount)
	store.repo.a.Status = StatusError
	store.repo.a.ErrorMessage = "Token revoked (401): synthetic"
	s.Tick(t.Context())
	require.Equal(t, "succeeded", store.cfg.State)
	require.Equal(t, 2, tokens.calls)
	require.Zero(t, store.cfg.RetryCount)
}

func TestAutoReloginRetryStopsOnVerification(t *testing.T) {
	for _, reason := range []string{"captcha_required", "login_rejected", "manual_required"} {
		t.Run(reason, func(t *testing.T) {
			s, store, _, _, _ := reloginFixture(t)
			s.authorize = func(context.Context, oauthimport.BrowserInput) oauthimport.BrowserResult {
				return oauthimport.BrowserResult{Status: "browser_failed", Reason: "auth_navigation_timeout"}
			}
			s.Tick(t.Context())
			require.Equal(t, "retry_wait", store.cfg.State)
			due := time.Now().Add(-time.Second)
			store.cfg.NextRetryAt = &due
			s.authorize = func(context.Context, oauthimport.BrowserInput) oauthimport.BrowserResult {
				if reason == "captcha_required" {
					return oauthimport.BrowserResult{Status: "manual_required", Reason: reason, HTTPStatus: 403}
				}
				return oauthimport.BrowserResult{Status: reason}
			}
			s.tick(t.Context(), true)
			require.Equal(t, "blocked", store.cfg.State)
			require.Equal(t, reason, store.cfg.Reason)
			require.Nil(t, store.cfg.NextRetryAt)
		})
	}
}
func TestAutoReloginJitterCancellationDoesNotLaunchBrowser(t *testing.T) {
	s, store, tokens, _, _ := reloginFixture(t)
	s.wait = func(ctx context.Context, _ time.Duration) error {
		_, err := s.Configure(ctx, 1, false, nil)
		require.NoError(t, err)
		return ctx.Err()
	}
	s.authorize = func(context.Context, oauthimport.BrowserInput) oauthimport.BrowserResult {
		t.Fatal("browser must not launch after opt-out")
		return oauthimport.BrowserResult{}
	}
	s.Tick(t.Context())
	require.Equal(t, "disabled", store.cfg.State)
	require.Zero(t, tokens.calls)
}

type retryCandidateObserver struct {
	AutoReloginStore
	calls chan bool
}

func (s *retryCandidateObserver) Candidates(ctx context.Context, after int64, retriesOnly bool) ([]int64, error) {
	select {
	case s.calls <- retriesOnly:
	case <-ctx.Done():
	}
	return nil, nil
}
func TestAutoReloginRetryPollingDoesNotWaitOneMinute(t *testing.T) {
	store := &retryCandidateObserver{calls: make(chan bool, 2)}
	s := NewAutoReloginService(store, nil, nil, nil, nil, nil, nil, nil, nil)
	s.Start()
	defer s.Stop()
	select {
	case retriesOnly := <-store.calls:
		require.True(t, retriesOnly)
	case <-time.After(5 * time.Second):
		t.Fatal("due retry polling did not start promptly")
	}
}
