package oauthimport

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestImportAuthorizationRetryPolicy(t *testing.T) {
	for _, reason := range []string{"proxy_connection_failed", "auth_navigation_timeout", "auth_navigation_failed", "browser_launch_failed", "timeout", "auth_http_error"} {
		for retries := 0; retries < 2; retries++ {
			for range 50 {
				delay := importRetryDelay(Result{State: "failed", Reason: reason, HTTPStatus: 503}, retries)
				require.GreaterOrEqual(t, delay, 10*time.Second)
				require.LessOrEqual(t, delay, 30*time.Second)
			}
		}
		require.Zero(t, AuthorizationRetryDelay(reason, 503, 2))
		require.Zero(t, AuthorizationRetryDelay(reason, 503, -1))
	}
	for _, status := range []int{0, 200, 400, 401, 403, 404, 600} {
		require.Zero(t, AuthorizationRetryDelay("auth_http_error", status, 0))
	}
	for _, status := range []int{408, 429, 500, 502, 503, 504} {
		require.Positive(t, AuthorizationRetryDelay("auth_http_error", status, 0))
	}
	for _, reason := range []string{"captcha_required", "manual_required", "login_rejected", "mail_timeout", "workspace_required", "proxy_changed", "proxy_unavailable", "configuration_changed", "token_exchange_failed", "account_save_failed", "save_unconfirmed", "worker_protocol_error", "unknown"} {
		require.Zero(t, importRetryDelay(Result{State: "failed", Reason: reason}, 0), reason)
	}
	for _, result := range []Result{
		{State: "manual_required", Reason: "timeout"}, {State: "unconfirmed", Reason: "timeout"},
		{State: "succeeded", Reason: "timeout"}, {State: "failed", Reason: "timeout", AccountID: 1},
		{State: "failed", Reason: "timeout", Action: "updated"}, {State: "failed", Reason: "timeout", Verification: "pending"},
	} {
		require.Zero(t, importRetryDelay(result, 0))
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, WaitDelay(ctx, time.Hour), context.Canceled)
	require.NoError(t, WaitDelay(t.Context(), 0))
}

func TestImportQueueRetriesPerRow(t *testing.T) {
	for _, successAt := range []int{0, 2, 3} {
		t.Run(fmt.Sprint(successAt), func(t *testing.T) {
			calls := map[int]int{}
			bindings := map[int]*AttemptBinding{}
			var q *Queue
			q = NewQueue(func(ctx context.Context, e Entry, opts Options, stage func(string)) Result {
				calls[e.Line]++
				require.NoError(t, ctx.Err())
				deadline, ok := ctx.Deadline()
				require.True(t, ok)
				require.WithinDuration(t, time.Now().Add(4*time.Minute), deadline, time.Second)
				require.Equal(t, e.ProxyID, *opts.ProxyID)
				require.Equal(t, "workspace-one", opts.WorkspaceID)
				if bindings[e.Line] == nil {
					bindings[e.Line] = opts.Binding
				} else {
					require.Same(t, bindings[e.Line], opts.Binding)
				}
				stage("authorizing")
				if e.Line != 2 || calls[e.Line] == successAt {
					return Result{State: "succeeded", AccountID: int64(e.Line), Action: "created"}
				}
				return Result{State: "failed", Reason: "auth_http_error", HTTPStatus: 503}
			})
			waits := 0
			q.wait = func(ctx context.Context, delay time.Duration) error {
				waits++
				require.GreaterOrEqual(t, delay, 10*time.Second)
				require.LessOrEqual(t, delay, 30*time.Second)
				job, err := q.Get(1, "retry")
				require.NoError(t, err)
				row := job.Rows[1]
				require.False(t, job.Done)
				require.Equal(t, "running", row.State)
				require.Equal(t, "waiting_retry", row.Stage)
				require.Equal(t, "auth_http_error", row.Reason)
				require.Equal(t, 503, row.HTTPStatus)
				require.Equal(t, waits-1, row.RetryCount)
				require.WithinDuration(t, time.Now().Add(delay), *row.NextRetryAt, time.Second)
				require.Equal(t, "waiting_retry", row.Progress[len(row.Progress)-1].Stage)
				*row.NextRetryAt = time.Time{}
				again, err := q.Get(1, "retry")
				require.NoError(t, err)
				require.False(t, again.Rows[1].NextRetryAt.IsZero())
				return ctx.Err()
			}
			rows := []Entry{{Line: 1, Email: "one@example.com", ProxyID: 41}, {Line: 2, Email: "two@example.com", ProxyID: 42}, {Line: 3, Email: "three@example.com", ProxyID: 43}}
			_, err := q.Submit(t.Context(), 1, "retry", rows, Options{WorkspaceID: "workspace-one"})
			require.NoError(t, err)
			job := waitJob(t, q, "retry")
			attempts := successAt
			if attempts == 0 {
				attempts = 3
			}
			require.Equal(t, map[int]int{1: 1, 2: attempts, 3: 1}, calls)
			require.Equal(t, attempts-1, waits)
			require.Equal(t, attempts-1, job.Rows[1].RetryCount)
			require.Nil(t, job.Rows[1].NextRetryAt)
			require.NotSame(t, bindings[1], bindings[2])
			if successAt == 0 {
				require.Equal(t, "failed", job.Rows[1].State)
			} else {
				require.Equal(t, "succeeded", job.Rows[1].State)
			}
			reconciled, err := q.Reconcile(1, "retry", []Result{{Line: 2, Email: "two@example.com", State: "succeeded", AccountID: 2}})
			require.NoError(t, err)
			require.Equal(t, attempts-1, reconciled.Rows[1].RetryCount)
			require.Nil(t, reconciled.Rows[1].NextRetryAt)
		})
	}
}

func TestImportQueueCancelRetryWait(t *testing.T) {
	waiting := make(chan struct{})
	calls := 0
	q := NewQueue(func(context.Context, Entry, Options, func(string)) Result {
		calls++
		return Result{State: "failed", Reason: "timeout"}
	})
	q.wait = func(ctx context.Context, _ time.Duration) error { close(waiting); <-ctx.Done(); return ctx.Err() }
	_, err := q.Submit(t.Context(), 1, "cancel-retry", []Entry{{Line: 1}, {Line: 2}}, Options{})
	require.NoError(t, err)
	select {
	case <-waiting:
	case <-time.After(time.Second):
		t.Fatal("retry wait not reached")
	}
	require.NoError(t, q.Cancel(1, "cancel-retry"))
	job := waitJob(t, q, "cancel-retry")
	require.Equal(t, 1, calls)
	for _, row := range job.Rows {
		require.Equal(t, "cancelled", row.State)
		require.Nil(t, row.NextRetryAt)
		require.Zero(t, row.RetryCount)
	}
}

func TestImportBindingNeverSerialized(t *testing.T) {
	raw, err := json.Marshal(Options{Binding: &AttemptBinding{Bound: true, ProxyFingerprint: "private-proxy", CredentialsFingerprint: "private-credentials"}})
	require.NoError(t, err)
	require.NotContains(t, string(raw), "private-")
}

func TestImportQueueDoesNotReplayUnsafeResults(t *testing.T) {
	for _, result := range []Result{
		{State: "manual_required", Reason: "captcha_required"},
		{State: "failed", Reason: "login_rejected"},
		{State: "failed", Reason: "token_exchange_failed"},
		{State: "failed", Reason: "configuration_changed"},
		{State: "unconfirmed", Reason: "save_unconfirmed"},
		{State: "failed", Reason: "timeout", AccountID: 42},
		{State: "succeeded", AccountID: 42},
	} {
		t.Run(result.State+"_"+result.Reason, func(t *testing.T) {
			calls := 0
			q := NewQueue(func(context.Context, Entry, Options, func(string)) Result { calls++; return result })
			q.wait = func(context.Context, time.Duration) error {
				t.Error("unsafe result scheduled retry")
				return context.Canceled
			}
			_, err := q.Submit(t.Context(), 1, "unsafe", []Entry{{Line: 1}}, Options{})
			require.NoError(t, err)
			job := waitJob(t, q, "unsafe")
			require.Equal(t, 1, calls)
			require.Equal(t, result.State, job.Rows[0].State)
			require.Zero(t, job.Rows[0].RetryCount)
		})
	}
}

func TestImportAttemptPanicCancelsAttemptContext(t *testing.T) {
	var attempt context.Context
	q := NewQueue(func(ctx context.Context, _ Entry, _ Options, _ func(string)) Result {
		attempt = ctx
		panic("synthetic")
	})
	_, err := q.Submit(t.Context(), 1, "panic-context", []Entry{{Line: 1}}, Options{})
	require.NoError(t, err)
	job := waitJob(t, q, "panic-context")
	require.Equal(t, "internal_error", job.Rows[0].Reason)
	require.ErrorIs(t, attempt.Err(), context.Canceled)
}
