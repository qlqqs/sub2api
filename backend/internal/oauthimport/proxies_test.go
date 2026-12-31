package oauthimport

import (
	"context"
	"reflect"
	"testing"
)

func TestOAuthImportProxyPlans(t *testing.T) {
	rows := []Entry{{Line: 1, Email: "one@example.com"}, {Line: 3, Email: "two@example.com"}, {Line: 4, Email: "three@example.com"}}
	if err := AllocateProxies(rows, ProxyPlan{Mode: "sequential", IDs: []int64{9, 3}}); err != nil {
		t.Fatal(err)
	}
	if rows[0].ProxyID != 9 || rows[1].ProxyID != 3 || rows[2].ProxyID != 9 {
		t.Fatal("sequence or wrap lost")
	}
	manual := ProxyPlan{Mode: "manual", Assignments: []ProxyAssignment{{Line: 4, Email: rows[2].Email, ProxyID: 7}, {Line: 1, Email: rows[0].Email, ProxyID: 8}, {Line: 3, Email: rows[1].Email, ProxyID: 7}}}
	if err := AllocateProxies(rows, manual); err != nil {
		t.Fatal(err)
	}
	if rows[0].ProxyID != 8 || rows[1].ProxyID != 7 || rows[2].ProxyID != 7 {
		t.Fatal("manual assignments lost")
	}
	badPlans := []ProxyPlan{
		{}, {Mode: "sequential"}, {Mode: "sequential", IDs: []int64{9, 9}}, {Mode: "sequential", IDs: []int64{0}},
		{Mode: "manual", Assignments: manual.Assignments[:2]},
		{Mode: "manual", Assignments: []ProxyAssignment{{Line: 1, Email: rows[0].Email, ProxyID: 8}, {Line: 3, Email: rows[2].Email, ProxyID: 7}, {Line: 4, Email: rows[1].Email, ProxyID: 7}}},
		{Mode: "manual", Assignments: []ProxyAssignment{{Line: 1, Email: rows[0].Email, ProxyID: 8}, {Line: 1, Email: rows[1].Email, ProxyID: 7}, {Line: 4, Email: rows[2].Email, ProxyID: 7}}},
		{Mode: "manual", IDs: []int64{9}, Assignments: manual.Assignments},
	}
	for _, plan := range badPlans {
		before := append([]Entry(nil), rows...)
		if err := AllocateProxies(rows, plan); err == nil {
			t.Fatal("invalid plan accepted")
		}
		if !reflect.DeepEqual(rows, before) {
			t.Fatal("invalid plan partially mutated rows")
		}
	}
}

func TestOAuthImportQueueKeepsProxiesAfterFailedOrSkippedRows(t *testing.T) {
	entries := []Entry{{Line: 1, Email: "one@example.com"}, {Line: 2, Email: "two@example.com"}, {Line: 3, Email: "three@example.com"}}
	plan := ProxyPlan{Mode: "sequential", IDs: []int64{4, 8}}
	if err := AllocateProxies(entries, plan); err != nil {
		t.Fatal(err)
	}
	entered, proceed := make(chan struct{}), make(chan struct{})
	var observed []int64
	q := NewQueue(func(_ context.Context, e Entry, opts Options, _ func(string)) Result {
		if e.Line == 1 {
			close(entered)
			<-proceed
		}
		observed = append(observed, *opts.ProxyID)
		// The runner cannot alter the fixed IDs of later rows through shared pointers.
		*opts.ProxyID = 999
		if e.Line == 1 {
			return Result{State: "skipped", AccountID: 12}
		}
		if e.Line == 2 {
			return Result{State: "failed", Reason: "proxy_unavailable"}
		}
		return Result{State: "succeeded", AccountID: 13}
	})
	j, err := q.Submit(context.Background(), 1, "fixed", entries, Options{})
	if err != nil {
		t.Fatal(err)
	}
	<-entered
	entries[1].ProxyID = 555
	plan.IDs[0] = 555
	close(proceed)
	j = waitJob(t, q, j.ID)
	if !reflect.DeepEqual(observed, []int64{4, 8, 4}) {
		t.Fatal("proxy assignment moved")
	}
	for i, want := range []int64{4, 8, 4} {
		if j.Rows[i].ProxyID != want {
			t.Fatal("job result did not retain original assignment")
		}
	}
}
