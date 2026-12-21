package runtime

import (
	"context"
	"testing"
)

func TestIsolationStrictFailsSafely(t *testing.T) {
	ctx := context.Background()
	rt := NewProcessRuntime()
	if ok, _, msg := rt.Probe(ctx); !ok {
		t.Skipf("process runtime unavailable: %s", msg)
	}
	dir := t.TempDir()
	_, err := rt.Start(ctx, Spec{
		Workload:   "iso",
		Allocation: "iso-0",
		Command:    []string{"/bin/sh", "-c", "echo hi"},
		WorkDir:    dir,
		Isolation:  string(IsolationStrict),
	})
	if err == nil {
		t.Fatalf("expected strict isolation to fail on this host, got nil")
	}
}

func TestIsolationNoneStarts(t *testing.T) {
	ctx := context.Background()
	rt := NewProcessRuntime()
	if ok, _, msg := rt.Probe(ctx); !ok {
		t.Skipf("process runtime unavailable: %s", msg)
	}
	dir := t.TempDir()
	h, err := rt.Start(ctx, Spec{
		Workload:   "iso",
		Allocation: "iso-none-0",
		Command:    []string{"/bin/sh", "-c", "echo hi"},
		WorkDir:    dir,
		Isolation:  string(IsolationNone),
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	_ = rt.Remove(ctx, h)
}

func TestIsolationBestEffortStarts(t *testing.T) {
	ctx := context.Background()
	rt := NewProcessRuntime()
	if ok, _, msg := rt.Probe(ctx); !ok {
		t.Skipf("process runtime unavailable: %s", msg)
	}
	dir := t.TempDir()
	h, err := rt.Start(ctx, Spec{
		Workload:   "iso",
		Allocation: "iso-be-0",
		Command:    []string{"/bin/sh", "-c", "echo hi"},
		WorkDir:    dir,
		Isolation:  string(IsolationBestEffort),
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	_ = rt.Remove(ctx, h)
}
