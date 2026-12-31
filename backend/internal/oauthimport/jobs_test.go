package oauthimport

import (
	"context"
	"testing"
	"time"
)

func TestImportDrainWaitsForOwnedJobs(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finish, ok := trackJob(cancel)
	if !ok {
		t.Fatal("fixture admission failed")
	}
	defer finish()
	done := make(chan struct{})
	go func() { WaitForJobs(ctx); close(done) }()
	select {
	case <-done:
		t.Fatal("drain returned with a running import")
	case <-time.After(75 * time.Millisecond):
	}
	finish()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("drain did not finish")
	}
}
func TestImportDrainDeadlineCancelsAndRejectsNewWork(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finish, ok := trackJob(cancel)
	if !ok {
		t.Fatal("fixture admission failed")
	}
	defer finish()
	BeginDrain()
	defer func() { jobDrain.Lock(); jobDrain.draining = false; jobDrain.Unlock() }()
	if _, ok = trackJob(func() {}); ok {
		t.Fatal("retiring process admitted a new import")
	}
	deadline, stop := context.WithCancel(t.Context())
	stop()
	WaitForJobs(deadline)
	if ctx.Err() == nil {
		t.Fatal("deadline did not cancel owned work")
	}
}
