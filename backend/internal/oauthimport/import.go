// Package oauthimport runs bounded, administrator-owned OAuth import jobs.
// Plaintext inputs are discarded after each row. Opt-in encrypted retention
// is handled separately by the automatic reauthorization service.
package oauthimport

import (
	"context"
	"encoding/base32"
	"errors"
	"fmt"
	"net/mail"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type Entry struct {
	ProxyID  int64  `json:"-"`
	Line     int    `json:"-"`
	Email    string `json:"email"`
	Password string `json:"password"`
	TOTP     string `json:"totp"`
	MailURL  string `json:"mail_url"`
}

type Options struct {
	Binding       *AttemptBinding `json:"-"`
	WorkspaceType string          `json:"workspace_type,omitempty"`
	ExistingMode  string          `json:"existing_mode"`
	WorkspaceID   string          `json:"workspace_id"`
	OwnerID       int64           `json:"-"`
	JobID         string          `json:"-"`
	TotalRows     int             `json:"-"`
	AutoRelogin   bool            `json:"auto_relogin"`
	ProxyID       *int64          `json:"-"`
	GroupIDs      []int64         `json:"group_ids"`
	Concurrency   int             `json:"concurrency"`
	Priority      int             `json:"priority"`
}

type Workspace struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

type Result struct {
	RetryCount    int         `json:"retry_count,omitempty"`
	NextRetryAt   *time.Time  `json:"next_retry_at,omitempty"`
	HTTPStatus    int         `json:"http_status,omitempty"`
	Stage         string      `json:"stage,omitempty"`
	StartedAt     *time.Time  `json:"started_at,omitempty"`
	FinishedAt    *time.Time  `json:"finished_at,omitempty"`
	Progress      []Progress  `json:"progress,omitempty"`
	Warning       string      `json:"warning,omitempty"`
	WorkspaceID   string      `json:"workspace_id,omitempty"`
	WorkspaceKind string      `json:"workspace_kind,omitempty"`
	Workspaces    []Workspace `json:"workspaces,omitempty"`
	Action        string      `json:"action,omitempty"`
	Verification  string      `json:"verification,omitempty"`
	ProxyID       int64       `json:"proxy_id,omitempty"`
	Line          int         `json:"line"`
	Email         string      `json:"email"`
	State         string      `json:"state"`
	Reason        string      `json:"reason,omitempty"`
	AccountID     int64       `json:"account_id,omitempty"`
}

type Job struct {
	ServerTime time.Time `json:"server_time,omitzero"`
	Recovered  bool      `json:"recovered,omitempty"`
	TotalRows  int       `json:"total_rows,omitempty"`
	ID         string    `json:"id"`
	Done       bool      `json:"done"`
	Rows       []Result  `json:"rows"`
	owner      int64
	ended      time.Time
	cancel     context.CancelFunc
}

type Runner func(context.Context, Entry, Options, func(string)) Result

type Queue struct {
	mu     sync.Mutex
	jobs   map[string]*Job
	active bool
	run    Runner
	store  JobStore
	runID  string
	wait   func(context.Context, time.Duration) error
}

var ErrBusy = errors.New("oauth import busy")
var ErrNotFound = errors.New("oauth import not found")

func NewQueue(run Runner) *Queue {
	return &Queue{jobs: make(map[string]*Job), run: run, runID: uuid.NewString(), wait: WaitDelay}
}

func (q *Queue) SetJobStore(store JobStore) { q.store = store }

func Parse(raw string) ([]Entry, error) {
	if len(raw) > 256*1024 {
		return nil, errors.New("导入内容过大")
	}
	var entries []Entry
	seen := map[string]bool{}
	for i, line := range strings.Split(strings.TrimPrefix(raw, "\ufeff"), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(strings.TrimSuffix(line, "\r"), "----")
		invalid := func(reason string) ([]Entry, error) { return nil, fmt.Errorf("第 %d 行%s", i+1, reason) }
		if len(fields) != 3 && len(fields) != 4 {
			return invalid("应包含三段或四段，以 ---- 分隔，邮件取码链接可省略")
		}
		email := strings.TrimSpace(fields[0])
		addr, err := mail.ParseAddress(email)
		if err != nil || addr.Address != email || len(email) > 254 {
			return invalid("邮箱格式无效")
		}
		if seen[strings.ToLower(email)] {
			return invalid("邮箱重复")
		}
		seen[strings.ToLower(email)] = true
		if fields[1] == "" || len(fields[1]) > 1024 {
			return invalid("密码为空或过长")
		}
		seed := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(fields[2]), " ", ""))
		if seed != "" {
			decoded, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(seed)
			if err != nil || len(decoded) < 10 || len(decoded) > 128 {
				return invalid("2FA 密钥无效")
			}
		}
		mailURL := ""
		if len(fields) == 4 && strings.TrimSpace(fields[3]) != "" {
			u, err := url.Parse(strings.TrimSpace(fields[3]))
			if err != nil || u.Scheme != "https" || u.Host != "url.swyel.com" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return invalid("取码地址须为 url.swyel.com 的 HTTPS messages/json 链接")
			}
			parts := strings.Split(strings.Trim(u.Path, "/"), "/")
			if len(parts) != 3 || (parts[0] != "messages" && parts[0] != "json") || parts[1] == "" || strings.ContainsAny(parts[1], " .\\\t\r\n") {
				return invalid("取码地址路径无效")
			}
			inbox, err := mail.ParseAddress(parts[2])
			if err != nil || inbox.Address != parts[2] {
				return invalid("取码地址中的邮箱无效")
			}
			u.Path = "/json/" + parts[1] + "/" + parts[2]
			u.RawPath = ""
			mailURL = u.String()
		}
		// Clone fields so retained result emails cannot keep the full credential
		// input buffer alive through a substring reference.
		entries = append(entries, Entry{Line: i + 1, Email: strings.Clone(email), Password: strings.Clone(fields[1]), TOTP: strings.Clone(seed), MailURL: mailURL})
		if len(entries) > 100 {
			return nil, errors.New("每批最多 100 个账号")
		}
	}
	if len(entries) == 0 {
		return nil, errors.New("请填写导入内容")
	}
	return entries, nil
}

func snapshot(j *Job) Job {
	result := Job{ServerTime: time.Now(), ID: j.ID, Done: j.Done, Recovered: j.Recovered, TotalRows: j.TotalRows, Rows: append([]Result(nil), j.Rows...)}
	for i := range result.Rows {
		if result.Rows[i].NextRetryAt != nil {
			next := *result.Rows[i].NextRetryAt
			result.Rows[i].NextRetryAt = &next
		}
		result.Rows[i].Progress = append([]Progress(nil), result.Rows[i].Progress...)
		result.Rows[i].Workspaces = append([]Workspace(nil), result.Rows[i].Workspaces...)
	}
	return result
}

func (q *Queue) Get(owner int64, id string) (Job, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	j := q.jobs[id]
	if j == nil || j.owner != owner {
		if q.store != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			return q.store.GetJob(ctx, owner, id)
		}
		return Job{}, ErrNotFound
	}
	return snapshot(j), nil
}

func (q *Queue) Submit(ctx context.Context, owner int64, id string, entries []Entry, opts Options) (Job, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for key, j := range q.jobs {
		if j.Done && time.Since(j.ended) > time.Hour {
			delete(q.jobs, key)
		}
	}
	if j := q.jobs[id]; j != nil {
		if j.owner != owner {
			return Job{}, ErrNotFound
		}
		return snapshot(j), nil
	}
	if q.active {
		return Job{}, ErrBusy
	}
	// Never retain credentials from a caller-owned buffer/slice after submission.
	entries = append([]Entry(nil), entries...)
	opts.GroupIDs = append([]int64(nil), opts.GroupIDs...)
	opts.OwnerID = owner
	opts.JobID = id
	opts.TotalRows = len(entries)
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	j := &Job{ID: id, owner: owner, cancel: cancel, TotalRows: len(entries)}
	for _, e := range entries {
		j.Rows = append(j.Rows, Result{Line: e.Line, Email: e.Email, ProxyID: e.ProxyID, State: "queued"})
	}
	finish, admitted := trackJob(cancel)
	if !admitted {
		cancel()
		clear(entries)
		return Job{}, ErrBusy
	}
	if q.store != nil {
		stored, created, err := q.store.CreateJob(ctx, owner, q.runID, snapshot(j))
		if err != nil || !created {
			finish()
			cancel()
			clear(entries)
			return stored, err
		}
	}
	q.jobs[id] = j
	q.active = true
	go func() {
		defer finish()
		defer cancel()
		heartbeatCtx, stopHeartbeat := context.WithCancel(runCtx)
		heartbeatDone := make(chan struct{})
		go func() {
			defer close(heartbeatDone)
			if q.store == nil {
				return
			}
			ticker := time.NewTicker(2 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-heartbeatCtx.Done():
					return
				case <-ticker.C:
					q.mu.Lock()
					state := snapshot(j)
					q.mu.Unlock()
					saveCtx, stop := context.WithTimeout(heartbeatCtx, 3*time.Second)
					cancelled, err := q.store.UpdateJob(saveCtx, owner, q.runID, state)
					stop()
					if err != nil || cancelled {
						cancel()
						return
					}
				}
			}
		}()
		defer func() {
			stopHeartbeat()
			<-heartbeatDone
			q.mu.Lock()
			defer q.mu.Unlock()
			// A runner panic must not leak secrets or leave the queue permanently busy.
			if recover() != nil {
				for i := range j.Rows {
					if j.Rows[i].State == "queued" || j.Rows[i].State == "running" {
						j.Rows[i].State = "failed"
						j.Rows[i].Reason = "internal_error"
						j.Rows[i].NextRetryAt = nil
						ended := time.Now()
						j.Rows[i].FinishedAt = &ended
						logger.FromContext(runCtx).Warn("oauth_import.row_panicked", zap.String("job_id", id), zap.Int("line", j.Rows[i].Line))
					}
				}
			}
			clear(entries)
			j.Done = true
			j.ended = time.Now()
			q.active = false
			if q.store != nil {
				saveCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
				defer stop()
				if _, err := q.store.UpdateJob(saveCtx, owner, q.runID, snapshot(j)); err != nil {
					logger.FromContext(saveCtx).Warn("oauth_import.job_status_save_failed", zap.String("job_id", id))
				}
			}
		}()
		for i, e := range entries {
			if runCtx.Err() != nil {
				q.mu.Lock()
				j.Rows[i].State = "cancelled"
				q.mu.Unlock()
				entries[i] = Entry{}
				continue
			}
			q.mu.Lock()
			j.Rows[i].State = "running"
			started := time.Now()
			j.Rows[i].StartedAt = &started
			q.mu.Unlock()
			log := logger.FromContext(runCtx).With(zap.String("component", "oauth_import"), zap.String("job_id", id), zap.Int("line", e.Line), zap.Int64("proxy_id", e.ProxyID))
			log.Info("oauth_import.row_started")
			rowOpts := opts
			rowOpts.Binding = &AttemptBinding{}
			rowOpts.ProxyID = nil
			if e.ProxyID > 0 {
				proxyID := e.ProxyID
				rowOpts.ProxyID = &proxyID
			}
			reportStage := func(stage string) {
				if !validProgressStage(stage) {
					return
				}
				q.mu.Lock()
				row := &j.Rows[i]
				if row.Stage == stage || row.Stage == "cancel_requested" {
					q.mu.Unlock()
					return
				}
				row.Stage, row.Reason = stage, stage
				row.Progress = append(row.Progress, Progress{Stage: stage, At: time.Now()})
				if len(row.Progress) > 32 {
					row.Progress = append([]Progress(nil), row.Progress[len(row.Progress)-32:]...)
				}
				q.mu.Unlock()
				log.Info("oauth_import.stage", zap.String("stage", stage), zap.Int64("elapsed_ms", time.Since(started).Milliseconds()))
			}
			var result Result
			for retries := 0; ; retries++ {
				if runCtx.Err() != nil {
					result = Result{State: "cancelled"}
					break
				}
				q.mu.Lock()
				j.Rows[i].RetryCount = retries
				j.Rows[i].NextRetryAt = nil
				j.Rows[i].HTTPStatus = 0
				j.Rows[i].Reason = ""
				q.mu.Unlock()
				result = func() Result {
					attemptCtx, stopAttempt := context.WithTimeout(runCtx, 4*time.Minute)
					defer stopAttempt()
					return q.run(attemptCtx, e, rowOpts, reportStage)
				}()
				delay := importRetryDelay(result, retries)
				if runCtx.Err() != nil || delay <= 0 {
					break
				}
				next := time.Now().Add(delay)
				q.mu.Lock()
				row := &j.Rows[i]
				row.Reason = result.Reason
				row.HTTPStatus = result.HTTPStatus
				row.Stage = "waiting_retry"
				row.NextRetryAt = &next
				row.Progress = append(row.Progress, Progress{Stage: "waiting_retry", At: time.Now()})
				if len(row.Progress) > 32 {
					row.Progress = append([]Progress(nil), row.Progress[len(row.Progress)-32:]...)
				}
				q.mu.Unlock()
				log.Info("oauth_import.retry_scheduled", zap.Int("retry", retries+1), zap.String("reason", safeLogCode(result.Reason)), zap.Int("http_status", result.HTTPStatus), zap.Time("next_retry_at", next))
				if err := q.wait(runCtx, delay); err != nil {
					result = Result{State: "cancelled"}
					break
				}
			}
			entries[i] = Entry{}
			result.Line = e.Line
			result.Email = e.Email
			result.ProxyID = e.ProxyID
			if runCtx.Err() != nil && result.AccountID == 0 {
				result.State = "cancelled"
				result.Reason = ""
			}
			finished := time.Now()
			q.mu.Lock()
			result.StartedAt, result.FinishedAt = &started, &finished
			result.Stage = j.Rows[i].Stage
			result.RetryCount = j.Rows[i].RetryCount
			result.NextRetryAt = nil
			result.Progress = j.Rows[i].Progress
			j.Rows[i] = result
			q.mu.Unlock()
			// Reasons originate from bounded handler/worker classifications.
			log.Info("oauth_import.row_finished", zap.String("state", safeLogCode(result.State)), zap.String("reason", safeLogCode(result.Reason)), zap.String("stage", result.Stage), zap.Int("http_status", result.HTTPStatus), zap.Int64("elapsed_ms", time.Since(started).Milliseconds()))
		}
	}()
	return snapshot(j), nil
}

func (q *Queue) Cancel(owner int64, id string) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	j := q.jobs[id]
	if q.store != nil {
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := q.store.CancelJob(ctx, owner, id); err != nil {
			return err
		}
		if j == nil {
			return nil
		}
	}
	if j == nil || j.owner != owner {
		return ErrNotFound
	}
	for i := range j.Rows {
		if j.Rows[i].State == "running" && j.Rows[i].Stage != "cancel_requested" {
			j.Rows[i].Stage = "cancel_requested"
			j.Rows[i].Progress = append(j.Rows[i].Progress, Progress{Stage: "cancel_requested", At: time.Now()})
		}
	}
	j.cancel()
	return nil
}

// Reconcile updates a completed in-memory job from durable receipts. It never
// resumes interrupted rows or retains credential input.
func (q *Queue) Reconcile(owner int64, id string, rows []Result) (Job, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	job := q.jobs[id]
	if job == nil || job.owner != owner {
		if q.store == nil {
			return Job{}, ErrNotFound
		}
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		stored, err := q.store.GetJob(ctx, owner, id)
		if err != nil {
			return Job{}, err
		}
		job = &stored
	}
	if !job.Done {
		return Job{}, ErrBusy
	}
	byLine := map[int]Result{}
	for _, row := range rows {
		byLine[row.Line] = row
	}
	for i, row := range job.Rows {
		if saved, ok := byLine[row.Line]; ok && strings.EqualFold(saved.Email, row.Email) {
			if row.Reason == "auto_relogin_setup_failed" && saved.State == "succeeded" {
				saved.Reason = row.Reason
			}
			if row.Warning != "" {
				saved.Warning = row.Warning
			}
			saved.Stage, saved.StartedAt, saved.FinishedAt, saved.Progress = row.Stage, row.StartedAt, row.FinishedAt, row.Progress
			saved.RetryCount = row.RetryCount
			saved.NextRetryAt = nil
			saved.Workspaces = append([]Workspace(nil), saved.Workspaces...)
			job.Rows[i] = saved
		}
	}
	return snapshot(job), nil
}
