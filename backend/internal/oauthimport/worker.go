package oauthimport

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

type BrowserInput struct {
	WorkspaceType string       `json:"workspace_type,omitempty"`
	OnProgress    func(string) `json:"-"`
	WorkspaceID   string       `json:"workspace_id,omitempty"`
	Entry
	AuthURL  string `json:"auth_url"`
	ProxyURL string `json:"proxy_url,omitempty"`
}
type BrowserResult struct {
	HTTPStatus    int         `json:"http_status,omitempty"`
	Reason        string      `json:"reason,omitempty"`
	WorkspaceID   string      `json:"workspace_id,omitempty"`
	WorkspaceKind string      `json:"workspace_kind,omitempty"`
	Workspaces    []Workspace `json:"workspaces,omitempty"`
	Code          string      `json:"code,omitempty"`
	State         string      `json:"state,omitempty"`
	Status        string      `json:"status"`
}

func WorkerPath() string {
	if path := os.Getenv("OAUTH_IMPORT_WORKER"); path != "" {
		return path
	}
	return "/app/oauth-import/worker.mjs"
}
func Available() bool {
	path := WorkerPath()
	_, err := os.Stat(path)
	_, nodeErr := exec.LookPath("node")
	return err == nil && nodeErr == nil && filepath.IsAbs(path)
}

type limitedOutput struct{ bytes.Buffer }

func (b *limitedOutput) Write(p []byte) (int, error) {
	if b.Len()+len(p) > 65536 {
		return 0, io.ErrShortBuffer
	}
	return b.Buffer.Write(p)
}

// Credentials are sent through stdin, never command arguments or environment.
// Browser diagnostics may contain credential-bearing URLs and are discarded.
var browserSlot = make(chan struct{}, 1)

func Authorize(ctx context.Context, input BrowserInput) BrowserResult {
	report := func(stage string) {
		if input.OnProgress != nil {
			input.OnProgress(stage)
		}
	}
	report("waiting_browser")
	select {
	case browserSlot <- struct{}{}:
		defer func() { <-browserSlot }()
	case <-ctx.Done():
		return BrowserResult{Status: "timeout"}
	}
	report("browser_starting")
	data, err := json.Marshal(input)
	if err != nil {
		return BrowserResult{Status: "internal_error"}
	}
	defer clear(data)
	cmd := exec.CommandContext(ctx, "node", WorkerPath())
	stopWithParent(cmd)
	// The browser helper does not need the application's database or signing secrets.
	for _, key := range []string{"PATH", "HOME", "USER", "LANG", "LC_ALL", "TZ", "TMPDIR", "LD_LIBRARY_PATH", "PLAYWRIGHT_CHROMIUM_EXECUTABLE_PATH"} {
		if value, ok := os.LookupEnv(key); ok {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
	}
	cmd.Stdin = bytes.NewReader(data)
	cmd.Stderr = &progressOutput{emit: report}
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 5 * time.Second
	var out limitedOutput
	cmd.Stdout = &out
	if err = cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return BrowserResult{Status: "timeout"}
		}
		return BrowserResult{Status: "browser_failed"}
	}
	var result BrowserResult
	if json.Unmarshal(out.Bytes(), &result) != nil {
		return BrowserResult{Status: "browser_failed", Reason: "worker_protocol_error"}
	}
	if len(result.Workspaces) > 100 || len(result.WorkspaceID) > 128 || len(result.WorkspaceKind) > 32 {
		return BrowserResult{Status: "browser_failed"}
	}
	for _, workspace := range result.Workspaces {
		if len(workspace.ID) > 128 || len(workspace.Kind) > 32 {
			return BrowserResult{Status: "browser_failed"}
		}
	}
	result.Reason = safeDiagnostic(result.Reason)
	if result.HTTPStatus < 100 || result.HTTPStatus > 599 {
		result.HTTPStatus = 0
	}
	switch result.Status {
	case "authorized", "manual_required", "login_rejected", "mail_timeout", "mail_unavailable", "timeout", "browser_failed", "workspace_required", "workspace_not_found", "workspace_invalid", "workspace_type_missing", "workspace_type_mismatch", "workspace_type_unconfirmed":
		return result
	default:
		return BrowserResult{Status: "browser_failed"}
	}
}
