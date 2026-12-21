//go:build integration

package runtime

import (
	"context"
	"testing"
	"time"
)

func TestDockerIntegrationPhase3Lifecycle(t *testing.T) {
	ctx := context.Background()
	rt := NewDockerRuntime()
	ok, _, msg := rt.Probe(ctx)
	if !ok {
		t.Skipf("docker daemon unavailable: %s", msg)
	}
	// Container creation/start/stop/remove smoke.
	dir := t.TempDir()
	h, err := rt.Start(ctx, Spec{
		Workload:   "docker-phase3",
		Allocation: "docker-phase3-0",
		Image:      "alpine:3.19",
		Command:    []string{"/bin/sh", "-c", "echo hello; sleep 2"},
		WorkDir:    dir,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	st, err := rt.Inspect(ctx, h)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	t.Logf("phase=%s", st.Phase)
	if err := rt.Stop(ctx, h, 5*time.Second); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if err := rt.Remove(ctx, h); err != nil {
		t.Fatalf("remove: %v", err)
	}
}

func TestDockerIntegrationPhase3SkipStatus(t *testing.T) {
	ctx := context.Background()
	rt := NewDockerRuntime()
	ok, _, msg := rt.Probe(ctx)
	if ok {
		t.Log("docker daemon available; integration tests run")
		return
	}
	t.Skipf("explicit skip: docker daemon unavailable (%s)", msg)
}
