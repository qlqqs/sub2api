package oauthimport

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

// Progress carries only a fixed stage code and a server timestamp. Browser text,
// URLs, credential inputs and OAuth grants never enter this channel.
type Progress struct {
	Stage string    `json:"stage"`
	At    time.Time `json:"at"`
}

func validProgressStage(stage string) bool { return ValidProgressStage(stage) }

// ValidProgressStage is shared by import and automatic reauthorization status.
func ValidProgressStage(stage string) bool {
	switch stage {
	case "waiting_retry", "waiting_verification", "verification_click_pending", "verification_clicked", "checking", "authorizing", "waiting_browser", "browser_starting", "mailbox_check",
		"opening_authorization", "entering_email", "entering_password", "entering_totp",
		"waiting_email", "entering_email_code", "selecting_workspace", "consent",
		"waiting_callback", "waiting_page", "authorized", "saving", "cancel_requested":
		return true
	}
	return false
}

func safeDiagnostic(reason string) string {
	switch reason {
	case "proxy_connection_failed", "auth_navigation_timeout", "auth_navigation_failed",
		"browser_launch_failed", "auth_page_stalled", "captcha_required", "federated_login",
		"unsupported_verification", "callback_not_received", "worker_protocol_error",
		"mailbox_url_missing", "mail_poll_unavailable", "auth_http_error":
		return reason
	}
	return ""
}

func (r BrowserResult) FailureReason() string {
	if reason := safeDiagnostic(r.Reason); reason != "" && r.Status != "authorized" {
		return reason
	}
	return r.Status
}

// Consume only our explicit protocol records. All other stderr is discarded,
// including oversized lines that might contain browser URLs or input values.
type progressOutput struct {
	pending  []byte
	dropping bool
	emit     func(string)
	events   int
}

func (p *progressOutput) Write(data []byte) (int, error) {
	size := len(data)
	for len(data) > 0 {
		part, rest, newline := bytes.Cut(data, []byte{'\n'})
		if !p.dropping {
			if len(p.pending)+len(part) <= 1024 {
				p.pending = append(p.pending, part...)
			} else {
				p.pending = nil
				p.dropping = true
			}
		}
		if !newline {
			break
		}
		if !p.dropping {
			raw, ok := strings.CutPrefix(string(p.pending), "S2IMPORT_PROGRESS ")
			var event struct {
				Stage string `json:"stage"`
			}
			if ok && json.Unmarshal([]byte(raw), &event) == nil && validProgressStage(event.Stage) && p.emit != nil && p.events < 128 {
				p.events++
				p.emit(event.Stage)
			}
		}
		p.pending = nil
		p.dropping = false
		data = rest
	}
	return size, nil
}

// Keep log fields finite even if a future runner returns unexpected text.
func safeLogCode(code string) string {
	switch code {
	case "waiting_retry", "waiting_verification", "verification_click_pending", "verification_clicked", "", "account_ambiguous", "account_check_failed", "account_mismatch", "account_save_failed", "account_type_unsupported", "already_exists", "auth_http_error", "auth_navigation_failed", "auth_navigation_timeout", "auth_page_stalled", "authorization_failed", "authorized", "authorizing", "auto_relogin_setup_failed", "browser_failed", "browser_launch_failed", "browser_starting", "cache_sync_pending", "callback_not_received", "cancel_requested", "cancelled", "captcha_required", "checking", "configuration_changed", "consent", "entering_email", "entering_email_code", "entering_password", "entering_totp", "failed", "federated_login", "fixed_proxy_mismatch", "internal_error", "login_rejected", "mail_poll_unavailable", "mail_timeout", "mail_unavailable", "mailbox_url_missing", "mailbox_check", "manual_required", "opening_authorization", "proxy_changed", "proxy_connection_failed", "proxy_unavailable", "queued", "running", "save_unconfirmed", "saved_configuration_changed", "saved_credentials_changed", "saving", "selecting_workspace", "skipped", "succeeded", "task_interrupted", "timeout", "token_exchange_failed", "unconfirmed", "unsupported_verification", "waiting_browser", "waiting_callback", "waiting_email", "waiting_page", "worker_protocol_error", "workspace_invalid", "workspace_type_missing", "workspace_type_mismatch", "workspace_type_unconfirmed", "workspace_mismatch", "workspace_not_found", "workspace_required", "workspace_unconfirmed":
		return code
	}
	return "unknown"
}
