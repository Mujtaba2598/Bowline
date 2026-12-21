//go:build integration

package runtime

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestDockerIntegration_Lifecycle exercises the Docker runtime against a real
// daemon: probe, start, inspect, logs, successful exit, removal, and stopping a
// running container. It is gated behind the "integration" build tag so that the
// normal test suite (and environments without Docker) are unaffected.
func TestDockerIntegration_Lifecycle(t *testing.T) {
	rt := NewDockerRuntime()
	ctx := context.Background()

	available, version, msg := rt.Probe(ctx)
	if !available {
		t.Skipf("docker daemon not available: %s", msg)
	}
	t.Logf("docker daemon version: %s", version)

	// 1. A short-lived container runs to completion with exit code 0.
	alloc := fmt.Sprintf("integration-%d", time.Now().UnixNano())
	spec := Spec{
		Namespace:  "default",
		Workload:   "integration-test",
		Allocation: alloc,
		Image:      "alpine:3.20",
		Command:    []string{"sh", "-c", "echo started; i=0; while [ $i -lt 3 ]; do echo tick $i; i=$((i+1)); sleep 0.2; done; echo done"},
	}
	handle, err := rt.Start(ctx, spec)
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	t.Cleanup(func() { _ = rt.Remove(context.Background(), handle) })
	if handle.ID == "" {
		t.Fatal("Start returned an empty container ID")
	}

	state, err := rt.Inspect(ctx, handle)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	t.Logf("initial phase: %s", state.Phase)

	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		state, err = rt.Inspect(ctx, handle)
		if err != nil {
			t.Fatalf("Inspect: %v", err)
		}
		if state.Phase == "Succeeded" || state.Phase == "Failed" {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	if state.Phase != "Succeeded" {
		t.Fatalf("expected Succeeded, got %s (exit=%v, message=%q)", state.Phase, state.ExitCode, state.Message)
	}
	if state.ExitCode == nil || *state.ExitCode != 0 {
		t.Fatalf("expected exit code 0, got %v", state.ExitCode)
	}

	lines, _, err := rt.Logs(ctx, handle, "")
	if err != nil {
		t.Fatalf("Logs: %v", err)
	}
	var output strings.Builder
	for _, line := range lines {
		output.WriteString(line.Message)
		output.WriteByte('\n')
	}
	t.Logf("container logs:\n%s", output.String())
	for _, want := range []string{"started", "tick", "done"} {
		if !strings.Contains(output.String(), want) {
			t.Fatalf("logs missing %q: %s", want, output.String())
		}
	}

	if err := rt.Remove(ctx, handle); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	state, err = rt.Inspect(ctx, handle)
	if err != nil {
		t.Fatalf("Inspect after Remove: %v", err)
	}
	if state.Phase != "Failed" || state.FailureReason != "NotFound" {
		t.Fatalf("expected NotFound after Remove, got %s/%s", state.Phase, state.FailureReason)
	}

	// 2. A running container can be stopped and removed.
	alloc2 := fmt.Sprintf("integration-%d", time.Now().UnixNano())
	spec2 := Spec{
		Namespace:  "default",
		Workload:   "integration-test",
		Allocation: alloc2,
		Image:      "alpine:3.20",
		Command:    []string{"sh", "-c", "trap 'echo terminated; exit 0' TERM; while true; do echo alive; sleep 1; done"},
	}
	handle2, err := rt.Start(ctx, spec2)
	if err != nil {
		t.Fatalf("Start (running): %v", err)
	}
	t.Cleanup(func() { _ = rt.Remove(context.Background(), handle2) })

	time.Sleep(1 * time.Second)
	state2, err := rt.Inspect(ctx, handle2)
	if err != nil {
		t.Fatalf("Inspect (running): %v", err)
	}
	if state2.Phase != "Running" {
		t.Fatalf("expected Running, got %s", state2.Phase)
	}
	if err := rt.Stop(ctx, handle2, 5*time.Second); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	deadline2 := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline2) {
		state2, _ = rt.Inspect(ctx, handle2)
		if state2.Phase != "Running" {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	if state2.Phase == "Running" {
		t.Fatal("container still running after Stop")
	}
	if err := rt.Remove(ctx, handle2); err != nil {
		t.Fatalf("Remove (running): %v", err)
	}
}
