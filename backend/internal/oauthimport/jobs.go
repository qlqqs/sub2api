package oauthimport

import (
	"context"
	"sync"
	"time"
)

// JobStore stores only the public snapshot and a fenced execution lease.
// It never receives Entry or Options, which can contain login material.
type JobStore interface {
	CreateJob(context.Context, int64, string, Job) (Job, bool, error)
	UpdateJob(context.Context, int64, string, Job) (bool, error)
	GetJob(context.Context, int64, string) (Job, error)
	CancelJob(context.Context, int64, string) error
}

var jobDrain = struct {
	sync.Mutex
	draining bool
	next     uint64
	active   map[uint64]context.CancelFunc
}{active: map[uint64]context.CancelFunc{}}

func trackJob(cancel context.CancelFunc) (func(), bool) {
	jobDrain.Lock()
	defer jobDrain.Unlock()
	if jobDrain.draining {
		return nil, false
	}
	jobDrain.next++
	id := jobDrain.next
	jobDrain.active[id] = cancel
	return func() { jobDrain.Lock(); delete(jobDrain.active, id); jobDrain.Unlock() }, true
}
func BeginDrain() { jobDrain.Lock(); jobDrain.draining = true; jobDrain.Unlock() }
func WaitForJobs(ctx context.Context) {
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		jobDrain.Lock()
		n := len(jobDrain.active)
		jobDrain.Unlock()
		if n == 0 {
			return
		}
		select {
		case <-ctx.Done():
			jobDrain.Lock()
			for _, cancel := range jobDrain.active {
				cancel()
			}
			jobDrain.Unlock()
			return
		case <-ticker.C:
		}
	}
}
