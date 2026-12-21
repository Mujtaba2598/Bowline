package runtime

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProcessRuntimeLifecycle(t *testing.T) {
	ctx := context.Background()
	rt := NewProcessRuntime()
	if ok, _, msg := rt.Probe(ctx); !ok {
		t.Skipf("process runtime unavailable: %s", msg)
	}
	// A shell loop that prints and exits after a short time.
	dir := t.TempDir()
	h, err := rt.Start(ctx, Spec{
		Workload:   "demo",
		Allocation: "demo-0",
		Command:    []string{"/bin/sh", "-c", "echo hello; sleep 0.3; echo bye; exit 3"},
		Env:        map[string]string{"BOWLINE_TEST": "1"},
		WorkDir:    dir,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if h.PID <= 0 || h.StartTicks == 0 {
		t.Fatalf("handle missing process identity: %+v", h)
	}
	st, err := rt.Inspect(ctx, h)
	if err != nil || st.Phase != "Running" {
		t.Fatalf("expected running, got %+v err=%v", st, err)
	}
	var collected []string
	cursor := ""
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		lines, next, err := rt.Logs(ctx, h, cursor)
		if err != nil {
			t.Fatalf("logs: %v", err)
		}
		for _, l := range lines {
			collected = append(collected, l.Message)
		}
		cursor = next
		st, err = rt.Inspect(ctx, h)
		if err != nil {
			t.Fatalf("inspect: %v", err)
		}
		if st.Phase != "Running" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if st.Phase != "Failed" || st.ExitCode == nil || *st.ExitCode != 3 {
		t.Fatalf("expected exit code 3 failure, got %+v", st)
	}
	if st.FailureReason != "ExitNonZero" {
		t.Fatalf("unexpected failure reason: %s", st.FailureReason)
	}
	// One final log read after exit.
	lines, _, _ := rt.Logs(ctx, h, cursor)
	for _, l := range lines {
		collected = append(collected, l.Message)
	}
	joined := strings.Join(collected, "\n")
	if !strings.Contains(joined, "hello") || !strings.Contains(joined, "bye") {
		t.Fatalf("logs missing output: %q", joined)
	}
	// Incremental reads must not repeat lines.
	if again, _, _ := rt.Logs(ctx, h, cursor); len(again) != 0 {
		t.Fatalf("logs repeated lines: %+v", again)
	}
}

func TestProcessRuntimeStopAndEnv(t *testing.T) {
	ctx := context.Background()
	rt := NewProcessRuntime()
	dir := t.TempDir()
	h, err := rt.Start(ctx, Spec{
		Workload:   "loop",
		Allocation: "loop-0",
		Command:    []string{"/bin/sh", "-c", "echo env=$BOWLINE_TEST; sleep 30"},
		Env:        map[string]string{"BOWLINE_TEST": "yes"},
		WorkDir:    dir,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		lines, _, _ := rt.Logs(ctx, h, "")
		if len(lines) > 0 && strings.Contains(lines[0].Message, "env=yes") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("env not visible in process output")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := rt.Stop(ctx, h, 2*time.Second); err != nil {
		t.Fatalf("stop: %v", err)
	}
	st, err := rt.Inspect(ctx, h)
	if err != nil {
		t.Fatalf("inspect: %v", err)
	}
	if st.Phase == "Running" {
		t.Fatalf("process still running after stop")
	}
	// Adoption: a fresh runtime instance (simulating agent restart) can still
	// inspect the handle from disk.
	rt2 := NewProcessRuntime()
	h2 := Handle{Runtime: "process", Allocation: "loop-0", WorkDir: dir, PID: h.PID, StartTicks: h.StartTicks, StartedAt: h.StartedAt, LogFile: h.LogFile}
	st2, err := rt2.Inspect(ctx, h2)
	if err != nil || st2.Phase == "Running" {
		t.Fatalf("adopted inspect: %+v err=%v", st2, err)
	}
}

func TestDockerBuildRunArgs(t *testing.T) {
	args, err := BuildRunArgs(Spec{
		Namespace:        "default",
		Workload:         "web",
		Allocation:       "web-0-abc123",
		Image:            "nginx:alpine",
		Command:          []string{"/bin/sh"},
		Args:             []string{"-c", "echo hi"},
		Env:              map[string]string{"B": "2", "A": "1"},
		CPULimitMilli:    500,
		MemoryLimitBytes: 128 << 20,
	})
	if err != nil {
		t.Fatalf("build args: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{
		"run -d --name bowline-web-0-abc123",
		"--label bowline.managed=true",
		"--memory 134217728 --memory-swap 134217728",
		"--cpus 0.500",
		"-e A=1 -e B=2",
		"--entrypoint /bin/sh nginx:alpine -c 'echo hi'",
	} {
		// Args are printed with quotes around "echo hi" only for readability.
		normJoined := strings.Join(args, " ")
		wantNorm := strings.ReplaceAll(want, "'", "")
		if !strings.Contains(strings.ReplaceAll(normJoined, "'", ""), strings.ReplaceAll(wantNorm, "'", "")) {
			t.Errorf("docker run args missing %q in: %s", want, joined)
		}
	}
	if _, err := BuildRunArgs(Spec{Allocation: "x"}); err == nil {
		t.Fatalf("expected error for missing image")
	}
}

func TestDockerRuntimeWithFakeCLI(t *testing.T) {
	ctx := context.Background()
	var calls [][]string
	rt := &DockerRuntime{bin: "docker", run: func(ctx context.Context, name string, args ...string) (string, string, error) {
		calls = append(calls, append([]string{name}, args...))
		switch args[0] {
		case "version":
			return "27.1.0\n", "", nil
		case "run":
			return "container-123\n", "", nil
		case "inspect":
			return `{"Id":"container-123","State":{"Status":"running","Running":true,"ExitCode":0,"StartedAt":"2026-01-01T00:00:00Z"}}`, "", nil
		case "stats":
			return "0.50%|10.5MiB / 64MiB\n", "", nil
		case "logs":
			return "2026-01-01T00:00:01.5Z first line\n2026-01-01T00:00:02.5Z second line\n", "", nil
		case "stop", "rm":
			return "", "", nil
		}
		return "", "unexpected command", nil
	}}
	if ok, version, _ := rt.Probe(ctx); !ok || version != "27.1.0" {
		t.Fatalf("probe: %v %q", ok, version)
	}
	h, err := rt.Start(ctx, Spec{Allocation: "web-0", Workload: "web", Namespace: "default", Image: "nginx"})
	if err != nil || h.ContainerID != "container-123" {
		t.Fatalf("start: %+v err=%v", h, err)
	}
	st, err := rt.Inspect(ctx, h)
	if err != nil || st.Phase != "Running" || st.Usage.CPUUsedMilli != 5 || st.Usage.MemoryUsedBytes != 11010048 {
		t.Fatalf("inspect: %+v err=%v", st, err)
	}
	lines, next, err := rt.Logs(ctx, h, "")
	if err != nil || len(lines) != 2 || lines[0].Message != "first line" || next == "" {
		t.Fatalf("logs: %+v next=%q err=%v", lines, next, err)
	}
	// Reading with the same cursor must not return the last line again.
	lines, _, _ = rt.Logs(ctx, h, next)
	if len(lines) != 0 {
		t.Fatalf("expected no duplicate lines, got %+v", lines)
	}
	if err := rt.Stop(ctx, h, 3*time.Second); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if err := rt.Remove(ctx, h); err != nil {
		t.Fatalf("remove: %v", err)
	}
	_ = os.RemoveAll(filepath.Join(t.TempDir(), "none"))
}
