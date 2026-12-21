package storage

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func testWorkload(name string) *v1.Workload {
	w := &v1.Workload{}
	w.APIVersion = v1.APIVersion
	w.Kind = v1.KindWorkload
	w.Metadata.Name = name
	w.Spec.Replicas = 1
	w.Spec.Runtime = v1.RuntimeProcess
	w.Spec.Command = []string{"/bin/sh", "-c", "sleep 60"}
	return w
}

func TestResourceCRUDAndVersioning(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)

	w := testWorkload("web")
	if err := Workloads.Create(ctx, s, w); err != nil {
		t.Fatalf("create: %v", err)
	}
	if w.Metadata.ResourceVersion == 0 || w.Metadata.UID == "" || w.Metadata.Generation != 1 {
		t.Fatalf("metadata not set: %+v", w.Metadata)
	}
	if w.Metadata.Namespace != v1.DefaultNamespace {
		t.Fatalf("namespace not defaulted: %q", w.Metadata.Namespace)
	}

	// Duplicate create must fail.
	if err := Workloads.Create(ctx, s, testWorkload("web")); !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("expected ErrAlreadyExists, got %v", err)
	}

	// Update status only: generation must not change.
	got, err := Workloads.Get(ctx, s, v1.DefaultNamespace, "web")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Spec.Replicas != 1 {
		t.Fatalf("unexpected replicas: %d", got.Spec.Replicas)
	}
	oldRV := got.Metadata.ResourceVersion
	got.Status.Phase = v1.WorkloadRunning
	if err := Workloads.Update(ctx, s, got); err != nil {
		t.Fatalf("update status: %v", err)
	}
	if got.Metadata.Generation != 1 {
		t.Fatalf("status update must not bump generation, got %d", got.Metadata.Generation)
	}
	if got.Metadata.ResourceVersion <= oldRV {
		t.Fatalf("resourceVersion did not increase")
	}

	// Stale update must fail with ErrConflict.
	stale := *got
	stale.Metadata.ResourceVersion = oldRV
	if err := Workloads.Update(ctx, s, &stale); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}

	// Spec update bumps generation.
	got.Spec.Replicas = 3
	if err := Workloads.Update(ctx, s, got); err != nil {
		t.Fatalf("update spec: %v", err)
	}
	if got.Metadata.Generation != 2 {
		t.Fatalf("spec update must bump generation, got %d", got.Metadata.Generation)
	}

	// Delete returns the previous object.
	prev, err := Workloads.Delete(ctx, s, v1.DefaultNamespace, "web")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if prev.Metadata.Name != "web" {
		t.Fatalf("unexpected deleted object")
	}
	if _, err := Workloads.Get(ctx, s, v1.DefaultNamespace, "web"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestListLabelSelectorAndNamespace(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	for _, tc := range []struct{ ns, name, tier string }{
		{"default", "a", "web"}, {"default", "b", "api"}, {"prod", "c", "web"},
	} {
		w := testWorkload(tc.name)
		w.Metadata.Namespace = tc.ns
		w.Metadata.Labels = map[string]string{"tier": tc.tier}
		if err := Workloads.Create(ctx, s, w); err != nil {
			t.Fatalf("create: %v", err)
		}
	}
	all, err := Workloads.List(ctx, s, "")
	if err != nil || len(all) != 3 {
		t.Fatalf("list all: %v len=%d", err, len(all))
	}
	prod, err := Workloads.List(ctx, s, "prod")
	if err != nil || len(prod) != 1 || prod[0].Metadata.Name != "c" {
		t.Fatalf("list prod: %v %d", err, len(prod))
	}
	web, err := Workloads.List(ctx, s, "", ListOptions{LabelSelector: map[string]string{"tier": "web"}})
	if err != nil || len(web) != 2 {
		t.Fatalf("label selector: %v %d", err, len(web))
	}
}

func TestChangeLogAndEvents(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	startRev, _ := s.Revision(ctx)

	w := testWorkload("api")
	if err := Workloads.Create(ctx, s, w); err != nil {
		t.Fatalf("create: %v", err)
	}
	w.Spec.Replicas = 2
	if err := Workloads.Update(ctx, s, w); err != nil {
		t.Fatalf("update: %v", err)
	}
	ev := &v1.Event{Type: v1.EventNormal, Reason: "Created", Message: "workload created", Severity: v1.SeverityInfo, Source: "test", Kind: v1.KindWorkload, Name: "api"}
	if err := s.AppendEvent(ctx, ev); err != nil {
		t.Fatalf("append event: %v", err)
	}
	if _, err := Workloads.Delete(ctx, s, v1.DefaultNamespace, "api"); err != nil {
		t.Fatalf("delete: %v", err)
	}

	changes, err := s.ChangesSince(ctx, startRev, 100)
	if err != nil {
		t.Fatalf("changes: %v", err)
	}
	if len(changes) != 4 {
		t.Fatalf("expected 4 changes, got %d", len(changes))
	}
	wantTypes := []string{"ADDED", "MODIFIED", "ADDED", "DELETED"}
	for i, c := range changes {
		if c.Type != wantTypes[i] {
			t.Fatalf("change %d: want %s got %s", i, wantTypes[i], c.Type)
		}
		if i > 0 && c.Revision <= changes[i-1].Revision {
			t.Fatalf("revisions must increase")
		}
	}
	if changes[1].Kind != v1.KindWorkload || changes[2].Event == nil || changes[2].Event.Reason != "Created" {
		t.Fatalf("unexpected change kinds: %+v", changes)
	}
	// The change payload must decode as a full object.
	var decoded v1.Workload
	if err := json.Unmarshal([]byte(changes[1].Object), &decoded); err != nil || decoded.Spec.Replicas != 2 {
		t.Fatalf("change payload decode: %v %+v", err, decoded)
	}

	events, err := s.ListEvents(ctx, EventFilter{Kind: v1.KindWorkload, Name: "api"})
	if err != nil || len(events) != 1 || events[0].Reason != "Created" {
		t.Fatalf("list events: %v %+v", err, events)
	}
}

func TestConcurrentUpdatesOneWinner(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	w := testWorkload("race")
	if err := Workloads.Create(ctx, s, w); err != nil {
		t.Fatalf("create: %v", err)
	}
	base, _ := Workloads.Get(ctx, s, v1.DefaultNamespace, "race")

	const n = 8
	var wg sync.WaitGroup
	results := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cp, err := Workloads.Get(ctx, s, v1.DefaultNamespace, "race")
			if err != nil {
				results <- err
				return
			}
			if cp.Metadata.ResourceVersion < base.Metadata.ResourceVersion {
				results <- errors.New("bad rv")
				return
			}
			cp.Status.Replicas = int32(i)
			// All goroutines read the same version in most runs; retry on conflict
			// to make progress, and verify no update is silently lost.
			for attempt := 0; attempt < 20; attempt++ {
				err = Workloads.Update(ctx, s, cp)
				if !errors.Is(err, ErrConflict) {
					break
				}
				cp, err = Workloads.Get(ctx, s, v1.DefaultNamespace, "race")
				if err != nil {
					break
				}
				cp.Status.Replicas = int32(i)
			}
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatalf("concurrent update: %v", err)
		}
	}
	final, _ := Workloads.Get(ctx, s, v1.DefaultNamespace, "race")
	rev, _ := s.Revision(ctx)
	if final.Metadata.ResourceVersion != rev {
		t.Fatalf("final rv %d != store revision %d", final.Metadata.ResourceVersion, rev)
	}
}

func TestPersistenceAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "persist.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	w := testWorkload("keep")
	if err := Workloads.Create(ctx, s, w); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	s2, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer s2.Close()
	got, err := Workloads.Get(ctx, s2, v1.DefaultNamespace, "keep")
	if err != nil || got.Metadata.UID != w.Metadata.UID {
		t.Fatalf("reopen get: %v", err)
	}
	// Writes continue from the persisted revision.
	got.Spec.Replicas = 5
	if err := Workloads.Update(ctx, s2, got); err != nil {
		t.Fatalf("update after reopen: %v", err)
	}
	if got.Metadata.ResourceVersion <= w.Metadata.ResourceVersion {
		t.Fatalf("revision did not continue after reopen")
	}
}

func TestLogsAuditSamplesAndCreds(t *testing.T) {
	ctx := context.Background()
	s := openTest(t)
	if err := s.AppendLogs(ctx, []v1.LogLine{
		{Allocation: "a1", Workload: "web", Namespace: "default", Stream: "stdout", Message: "one"},
		{Allocation: "a1", Workload: "web", Namespace: "default", Stream: "stdout", Message: "two"},
		{Allocation: "a2", Workload: "api", Namespace: "default", Stream: "stderr", Message: "three"},
	}); err != nil {
		t.Fatalf("logs: %v", err)
	}
	lines, err := s.GetLogs(ctx, LogFilter{Allocation: "a1", Tail: 1})
	if err != nil || len(lines) != 1 || lines[0].Message != "two" {
		t.Fatalf("tail logs: %v %+v", err, lines)
	}
	lines, err = s.GetLogs(ctx, LogFilter{Workload: "web", Namespace: "default"})
	if err != nil || len(lines) != 2 {
		t.Fatalf("workload logs: %v %d", err, len(lines))
	}

	if err := s.AppendAudit(ctx, &v1.AuditRecord{Actor: "admin", ActorType: "user", Verb: "create", Resource: "workloads", Name: "web", Result: "success", StatusCode: 201}); err != nil {
		t.Fatalf("audit: %v", err)
	}
	audit, err := s.ListAudit(ctx, AuditFilter{Actor: "admin"})
	if err != nil || len(audit) != 1 {
		t.Fatalf("list audit: %v %+v", err, audit)
	}

	if err := s.AppendSamples(ctx, []v1.MetricSample{
		{Kind: "node", Name: "n1", CPUUsedMilli: 100},
		{Kind: "node", Name: "n1", CPUUsedMilli: 200},
	}); err != nil {
		t.Fatalf("samples: %v", err)
	}
	samples, err := s.ListSamples(ctx, SampleFilter{Kind: "node", Name: "n1"})
	if err != nil || len(samples) != 2 || samples[0].CPUUsedMilli != 100 || samples[1].CPUUsedMilli != 200 {
		t.Fatalf("samples order: %v %+v", err, samples)
	}

	if err := s.PutNodeCredential(ctx, "n1", "hash1"); err != nil {
		t.Fatalf("put cred: %v", err)
	}
	ok, err := s.VerifyNodeCredential(ctx, "n1", "hash1")
	if err != nil || !ok {
		t.Fatalf("verify good cred: %v %v", err, ok)
	}
	ok, _ = s.VerifyNodeCredential(ctx, "n1", "hash2")
	if ok {
		t.Fatalf("verify bad cred must fail")
	}
	ok, _ = s.VerifyNodeCredential(ctx, "missing", "hash1")
	if ok {
		t.Fatalf("verify missing node must fail")
	}
}
