package oauthimport

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestImportProgressOnlyAcceptsBoundedProtocol(t *testing.T) {
	var stages []string
	writer := &progressOutput{emit: func(stage string) { stages = append(stages, stage) }}
	chunks := []string{
		"browser debug synthetic-password https://secret.example\n",
		"S2IMPORT_PROGRESS {\"stage\":\"entering_",
		"password\",\"password\":\"synthetic-password\"}\n",
		"S2IMPORT_PROGRESS {\"stage\":\"synthetic-password\"}\n",
		strings.Repeat("x", 2048) + "S2IMPORT_PROGRESS {\"stage\":\"consent\"}\n",
		"S2IMPORT_PROGRESS {\"stage\":\"waiting_email\"}\n",
	}
	for _, chunk := range chunks {
		n, err := writer.Write([]byte(chunk))
		require.NoError(t, err)
		require.Equal(t, len(chunk), n)
	}
	require.Equal(t, []string{"entering_password", "waiting_email"}, stages)
	require.LessOrEqual(t, len(writer.pending), 1024)
}

func TestImportQueueReportsLiveStagesAndKeepsTerminalHistory(t *testing.T) {
	entered, finish := make(chan struct{}), make(chan struct{})
	q := NewQueue(func(ctx context.Context, _ Entry, _ Options, stage func(string)) Result {
		stage("entering_password")
		stage("synthetic-password")
		stage("entering_password")
		close(entered)
		select {
		case <-finish:
		case <-ctx.Done():
		}
		return Result{State: "failed", Reason: "auth_page_stalled"}
	})
	_, err := q.Submit(t.Context(), 1, "job", []Entry{{Line: 1, Email: "demo@example.com", Password: "synthetic-password", ProxyID: 42}}, Options{})
	require.NoError(t, err)
	t.Cleanup(func() { _ = q.Cancel(1, "job") })
	<-entered
	live, err := q.Get(1, "job")
	require.NoError(t, err)
	require.False(t, live.Done)
	require.Equal(t, "entering_password", live.Rows[0].Stage)
	require.Len(t, live.Rows[0].Progress, 1)
	require.NotNil(t, live.Rows[0].StartedAt)
	require.False(t, live.ServerTime.IsZero())
	live.Rows[0].Progress[0].Stage = "changed"
	again, err := q.Get(1, "job")
	require.NoError(t, err)
	require.Equal(t, "entering_password", again.Rows[0].Progress[0].Stage)
	close(finish)
	done := waitJob(t, q, "job")
	require.Equal(t, "auth_page_stalled", done.Rows[0].Reason)
	require.Equal(t, "entering_password", done.Rows[0].Stage)
	require.NotNil(t, done.Rows[0].FinishedAt)
	raw, err := json.Marshal(done)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "synthetic-password")
}

func TestImportWorkerStreamsProgressBeforeCompletion(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "worker.mjs"), []byte("synthetic"), 0600))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "node"), []byte("#!/bin/sh\n/bin/cat >/dev/null\nprintf '%s\\n' 'S2IMPORT_PROGRESS {\"stage\":\"waiting_email\"}' >&2\nprintf '%s\\n' 'raw synthetic-password' >&2\nsleep 0.1\nprintf '%s' '{\"status\":\"manual_required\",\"reason\":\"auth_page_stalled\"}'\n"), 0700))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("OAUTH_IMPORT_WORKER", filepath.Join(dir, "worker.mjs"))
	seen := make(chan string, 8)
	completed := make(chan BrowserResult, 1)
	go func() { completed <- Authorize(t.Context(), BrowserInput{OnProgress: func(s string) { seen <- s }}) }()
	for _, want := range []string{"waiting_browser", "browser_starting", "waiting_email"} {
		select {
		case got := <-seen:
			require.Equal(t, want, got)
		case <-time.After(2 * time.Second):
			t.Fatal("live progress missing")
		}
	}
	result := <-completed
	require.Equal(t, "auth_page_stalled", result.FailureReason())
	require.Empty(t, safeDiagnostic("synthetic-password"))
	require.Equal(t, "unknown", safeLogCode("synthetic-password"))
}

func TestVerificationStagesUseExistingBoundedProgress(t *testing.T) {
	for _, stage := range []string{"waiting_verification", "verification_click_pending", "verification_clicked"} {
		if !ValidProgressStage(stage) {
			t.Fatalf("verification stage missing: %s", stage)
		}
		if safeLogCode(stage) != stage {
			t.Fatalf("verification stage cannot be logged: %s", stage)
		}
	}
}

func TestMissingMailboxDiagnosticStopsRetries(t *testing.T) {
	result := BrowserResult{Status: "manual_required", Reason: "mailbox_url_missing"}
	require.Equal(t, "mailbox_url_missing", result.FailureReason())
	require.Equal(t, "mailbox_url_missing", safeLogCode(result.FailureReason()))
	require.Zero(t, AuthorizationRetryDelay(result.FailureReason(), 0, 0))
}
