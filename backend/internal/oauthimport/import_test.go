package oauthimport

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const sample = "demo@example.com----synthetic-password----JBSWY3DPEHPK3PXP----https://url.swyel.com/messages/synthetic/demo@example.com"

func TestOAuthImportParse(t *testing.T) {
	rows, err := Parse("\ufeff\n" + sample + "\r\n")
	if err != nil || len(rows) != 1 || rows[0].Line != 2 || !strings.Contains(rows[0].MailURL, "/json/") {
		t.Fatalf("unexpected parse %v", err)
	}
	for _, raw := range []string{"", sample + "\n" + strings.ReplaceAll(sample, "demo@", "DEMO@"), strings.Replace(sample, "----JBSWY3DPEHPK3PXP----", "----123456----", 1), strings.Replace(sample, "url.swyel.com", "url.swyel.com.evil.test", 1), strings.Replace(sample, "/messages/", "/foo/", 1), sample + "----extra", strings.Replace(sample, "https://", "http://", 1)} {
		if _, err := Parse(raw); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
	if _, err := Parse(strings.Replace(sample, "JBSWY3DPEHPK3PXP", "", 1)); err != nil {
		t.Fatal("optional TOTP rejected")
	}
}
func waitJob(t *testing.T, q *Queue, id string) Job {
	t.Helper()
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		j, err := q.Get(1, id)
		if err != nil {
			t.Fatal(err)
		}
		if j.Done {
			return j
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("task did not end")
	return Job{}
}
func TestOAuthImportQueueIsolationCancellation(t *testing.T) {
	entered := make(chan struct{})
	count := 0
	q := NewQueue(func(ctx context.Context, _ Entry, _ Options, stage func(string)) Result {
		count++
		stage("authorizing")
		close(entered)
		<-ctx.Done()
		return Result{State: "failed", Reason: "timeout"}
	})
	rows, _ := Parse(sample + "\n" + strings.ReplaceAll(sample, "demo@", "second@"))
	ctx, cancel := context.WithCancel(context.Background())
	j, err := q.Submit(ctx, 1, "job", rows, Options{})
	if err != nil {
		t.Fatal(err)
	}
	rows[0].Password = "changed-by-caller"
	cancel() // Closing the HTTP connection must not stop the accepted job.
	<-entered
	if _, err = q.Get(2, "job"); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross-owner read")
	}
	if err = q.Cancel(2, "job"); !errors.Is(err, ErrNotFound) {
		t.Fatal("cross-owner cancellation")
	}
	if _, err = q.Submit(context.Background(), 1, "other", rows, Options{}); !errors.Is(err, ErrBusy) {
		t.Fatal("concurrent job accepted")
	}
	if _, err = q.Submit(context.Background(), 1, "job", rows, Options{}); err != nil {
		t.Fatal("idempotent retry failed")
	}
	if err = q.Cancel(1, j.ID); err != nil {
		t.Fatal(err)
	}
	j = waitJob(t, q, j.ID)
	if count != 1 || j.Rows[0].State != "cancelled" || j.Rows[1].State != "cancelled" {
		t.Fatal("cancel did not stop pending rows")
	}
	encoded, _ := json.Marshal(j)
	if strings.Contains(string(encoded), "synthetic") || strings.Contains(string(encoded), "JBSWY") || strings.Contains(string(encoded), "mail_url") {
		t.Fatal("secrets in public result")
	}
}
func TestOAuthImportPanicReleasesQueue(t *testing.T) {
	q := NewQueue(func(context.Context, Entry, Options, func(string)) Result { panic("synthetic secret must not escape") })
	rows, _ := Parse(sample)
	if _, err := q.Submit(context.Background(), 1, "panic", rows, Options{}); err != nil {
		t.Fatal(err)
	}
	j := waitJob(t, q, "panic")
	if j.Rows[0].State != "failed" || j.Rows[0].Reason != "internal_error" {
		t.Fatal("panic not contained")
	}
	if _, err := q.Submit(context.Background(), 1, "next", rows, Options{}); err != nil {
		t.Fatal("queue stuck")
	}
	waitJob(t, q, "next")
}

func TestOAuthImportWorkerProtocolAndEnvironment(t *testing.T) {
	dir := t.TempDir()
	worker := filepath.Join(dir, "worker.mjs")
	if err := os.WriteFile(worker, []byte("synthetic worker"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OAUTH_IMPORT_WORKER", worker)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("JWT_SECRET", "synthetic-env-secret")
	for _, tc := range []struct{ name, output, want string }{
		{"valid", `{"status":"authorized","code":"synthetic-code","state":"synthetic-state"}`, "authorized"},
		{"invalid", "credential-bearing unexpected output", "browser_failed"},
		{"unknown", `{"status":"unexpected-sensitive-message"}`, "browser_failed"},
		{"oversized", strings.Repeat("x", 70000), "browser_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := "#!/bin/sh\ntest -z \"$JWT_SECRET\" || exit 1\n/bin/cat >/dev/null\nprintf '%s' '" + tc.output + "'\n"
			if err := os.WriteFile(filepath.Join(dir, "node"), []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			result := Authorize(context.Background(), BrowserInput{Entry: Entry{Password: "synthetic-password"}})
			if result.Status != tc.want {
				t.Fatalf("unexpected status %s", result.Status)
			}
		})
	}
}

func TestOAuthImportParseOptionalMailbox(t *testing.T) {
	short := "demo@example.com----synthetic-password----JBSWY3DPEHPK3PXP"
	for _, raw := range []string{short, short + "----", short + "----  ", "\ufeff\n" + short + "\r\n"} {
		rows, err := Parse(raw)
		if err != nil || len(rows) != 1 {
			t.Fatalf("three-field parse failed: %v", err)
		}
		if rows[0].MailURL != "" || rows[0].Email != "demo@example.com" || rows[0].Password != "synthetic-password" || rows[0].TOTP != "JBSWY3DPEHPK3PXP" {
			t.Fatal("three-field values changed")
		}
	}
	rows, err := Parse(short + "\n" + strings.ReplaceAll(sample, "demo@", "second@"))
	if err != nil || len(rows) != 2 || rows[0].MailURL != "" || !strings.Contains(rows[1].MailURL, "/json/") {
		t.Fatal("mixed formats failed")
	}
	rows, err = Parse("demo@example.com----synthetic-password----")
	if err != nil || rows[0].TOTP != "" || rows[0].MailURL != "" {
		t.Fatal("optional verification inputs rejected")
	}
	for _, raw := range []string{"demo@example.com----synthetic-password", short + "----invalid-url", short + "--------", strings.Replace(short, "JBSWY3DPEHPK3PXP", "invalid-seed", 1), short + "\n" + sample} {
		if _, err := Parse(raw); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
}
