package server

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"syscall"
	"testing"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/agent"
	"github.com/Mujtaba2598/Bowline/pkg/sdk"
)

// startAgent runs a real agent (process runtime) against the test server. The
// agent reconciles desired allocations from heartbeats, starts real child
// processes, ships logs and reports status back over HTTP.
func startAgent(t *testing.T, base, joinToken, name string) context.CancelFunc {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
	a, err := agent.New(agent.Config{
		Server: base, JoinToken: joinToken, Name: name, Cluster: v1.DefaultCluster,
		DataDir: t.TempDir(), Runtimes: []string{v1.RuntimeProcess},
		HeartbeatInterval: 150 * time.Millisecond, PollInterval: 100 * time.Millisecond, Logger: logger,
	})
	if err != nil {
		t.Fatalf("agent.New: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = a.Run(ctx)
	}()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Errorf("agent did not stop within 10s")
		}
	}
	t.Cleanup(stop)
	return stop
}

func allocationsFor(t *testing.T, cl *sdk.Client, workload string) []*v1.Allocation {
	t.Helper()
	list, err := cl.ListAllocations(context.Background(), sdk.AllocationQuery{Namespace: "default", Workload: workload})
	if err != nil {
		t.Fatalf("list allocations: %v", err)
	}
	return list
}

// TestFullLifecycleWithRealAgent covers the first-release path: register a
// node, deploy a real process workload, observe status and logs, scale up and
// down, recover from a killed process, and delete the workload.
func TestFullLifecycleWithRealAgent(t *testing.T) {
	_, base := startTestServer(t, testConfig(t, nil))
	ctx := context.Background()
	admin := loginClient(t, base, "admin", testAdminPassword)
	startAgent(t, base, testJoinToken, "node-life")

	// 1. Node registers and becomes Ready with real capacity and runtimes.
	waitFor(t, 10*time.Second, 100*time.Millisecond, "node Ready", func() (bool, error) {
		nodes, err := admin.ListNodes(ctx)
		if err != nil {
			return false, err
		}
		for _, n := range nodes {
			if n.Metadata.Name == "node-life" && n.Status.Phase == v1.NodeReady && n.Status.Capacity.CPU > 0 && n.Status.Capacity.Memory > 0 {
				return true, nil
			}
		}
		return false, nil
	})
	nodes, _ := admin.ListNodes(ctx)
	var node *v1.Node
	for _, n := range nodes {
		if n.Metadata.Name == "node-life" {
			node = n
		}
	}
	if node == nil {
		t.Fatalf("node not found after registration")
	}
	if !node.RuntimeAvailable(v1.RuntimeProcess) {
		t.Errorf("node does not report the process runtime as available: %+v", node.Status.Runtimes)
	}
	if node.RuntimeAvailable(v1.RuntimeDocker) {
		t.Errorf("docker runtime must not be reported available in this environment: %+v", node.Status.Runtimes)
	}

	// 2. Deploy a workload with two replicas.
	wl := testWorkload("ticker", 2)
	wl.Spec.Command = []string{"sh", "-c", "echo boot-line; i=0; while true; do i=$((i+1)); echo tick $i; sleep 0.3; done"}
	if _, err := admin.CreateWorkload(ctx, wl); err != nil {
		t.Fatalf("create workload: %v", err)
	}
	waitFor(t, 20*time.Second, 150*time.Millisecond, "workload Running with 2 ready replicas", func() (bool, error) {
		w, err := admin.GetWorkload(ctx, "default", "ticker")
		if err != nil {
			return false, err
		}
		return w.Status.Phase == v1.WorkloadRunning && w.Status.ReadyReplicas == 2 && w.Status.Replicas == 2, nil
	})
	allocs := allocationsFor(t, admin, "ticker")
	if len(allocs) != 2 {
		t.Fatalf("allocations = %d, want 2", len(allocs))
	}
	for _, a := range allocs {
		if a.Status.Phase != v1.AllocRunning || a.Spec.Node != "node-life" {
			t.Errorf("allocation %s phase=%s node=%s, want Running on node-life", a.Metadata.Name, a.Status.Phase, a.Spec.Node)
		}
		if a.Status.PID <= 0 {
			t.Errorf("allocation %s has no PID", a.Metadata.Name)
		}
	}

	// 3. Logs from the real processes arrive at the control plane.
	waitFor(t, 10*time.Second, 150*time.Millisecond, "workload logs contain boot-line and tick", func() (bool, error) {
		lines, err := admin.WorkloadLogs(ctx, "default", "ticker", 200)
		if err != nil {
			return false, err
		}
		joined := ""
		for _, l := range lines {
			joined += l.Message + "\n"
		}
		return strings.Contains(joined, "boot-line") && strings.Contains(joined, "tick 2"), nil
	})

	// 4. Scale up to 3 and down to 1.
	if _, err := admin.ScaleWorkload(ctx, "default", "ticker", 3); err != nil {
		t.Fatalf("scale to 3: %v", err)
	}
	waitFor(t, 20*time.Second, 150*time.Millisecond, "3 running allocations", func() (bool, error) {
		allocs := allocationsFor(t, admin, "ticker")
		running := 0
		for _, a := range allocs {
			if a.Status.Phase == v1.AllocRunning {
				running++
			}
		}
		return len(allocs) == 3 && running == 3, nil
	})
	if _, err := admin.ScaleWorkload(ctx, "default", "ticker", 1); err != nil {
		t.Fatalf("scale to 1: %v", err)
	}
	waitFor(t, 20*time.Second, 150*time.Millisecond, "1 running allocation after scale down", func() (bool, error) {
		allocs := allocationsFor(t, admin, "ticker")
		if len(allocs) != 1 {
			return false, nil
		}
		w, err := admin.GetWorkload(ctx, "default", "ticker")
		if err != nil {
			return false, err
		}
		return allocs[0].Status.Phase == v1.AllocRunning && w.Status.ReadyReplicas == 1, nil
	})

	// 5. Kill the real process. The agent reports the failure (exit 137) and
	// the controller restarts the allocation. The new process must run.
	allocs = allocationsFor(t, admin, "ticker")
	victim := allocs[0]
	if err := syscall.Kill(victim.Status.PID, syscall.SIGKILL); err != nil {
		t.Fatalf("kill process %d: %v", victim.Status.PID, err)
	}
	waitFor(t, 25*time.Second, 150*time.Millisecond, "allocation recovered after kill", func() (bool, error) {
		cur, err := admin.GetAllocation(ctx, "default", victim.Metadata.Name)
		if err != nil {
			return false, err
		}
		return cur.Status.Phase == v1.AllocRunning && cur.Status.RestartCount >= 1 && cur.Status.PID > 0 && cur.Status.PID != victim.Status.PID, nil
	})
	// The diagnosis endpoint reports the observed failure with evidence.
	diag, err := admin.AllocationDiagnosis(ctx, "default", victim.Metadata.Name)
	if err != nil {
		t.Fatalf("diagnosis: %v", err)
	}
	if len(diag.Hypotheses) == 0 {
		t.Errorf("expected at least one failure hypothesis after a crash, got none")
	}
	// Events record the failure and the restart.
	waitFor(t, 10*time.Second, 150*time.Millisecond, "failure and restart events", func() (bool, error) {
		events, err := admin.ListEvents(ctx, sdk.EventQuery{Kind: v1.KindAllocation, Name: victim.Metadata.Name, Limit: 100})
		if err != nil {
			return false, err
		}
		var failed, restarted bool
		for _, e := range events {
			if e.Reason == "AllocationFailed" {
				failed = true
			}
			if e.Reason == "AllocationRestarting" || e.Reason == "Scheduled" {
				restarted = true
			}
		}
		return failed && restarted, nil
	})

	// 6. Delete the workload: allocations are removed and the process stops.
	pid := victim.Status.PID
	if _, err := admin.DeleteWorkload(ctx, "default", "ticker"); err != nil {
		t.Fatalf("delete workload: %v", err)
	}
	waitFor(t, 15*time.Second, 150*time.Millisecond, "allocations removed", func() (bool, error) {
		return len(allocationsFor(t, admin, "ticker")) == 0, nil
	})
	waitFor(t, 10*time.Second, 150*time.Millisecond, "workload process terminated", func() (bool, error) {
		return syscall.Kill(pid, 0) != nil, nil
	})
}

// TestNeverRestartWorkloadFails verifies that restartPolicy Never does not
// restart a failed allocation and the workload reports Failed honestly.
func TestNeverRestartWorkloadFails(t *testing.T) {
	_, base := startTestServer(t, testConfig(t, nil))
	ctx := context.Background()
	admin := loginClient(t, base, "admin", testAdminPassword)
	startAgent(t, base, testJoinToken, "node-never")

	waitFor(t, 10*time.Second, 100*time.Millisecond, "node Ready", func() (bool, error) {
		nodes, err := admin.ListNodes(ctx)
		if err != nil {
			return false, err
		}
		return len(nodes) == 1 && nodes[0].Status.Phase == v1.NodeReady, nil
	})

	wl := testWorkload("fails-once", 1)
	wl.Spec.RestartPolicy = v1.RestartNever
	wl.Spec.Command = []string{"sh", "-c", "echo about to fail >&2; exit 7"}
	if _, err := admin.CreateWorkload(ctx, wl); err != nil {
		t.Fatalf("create workload: %v", err)
	}
	waitFor(t, 20*time.Second, 150*time.Millisecond, "workload Failed and allocation Failed", func() (bool, error) {
		w, err := admin.GetWorkload(ctx, "default", "fails-once")
		if err != nil {
			return false, err
		}
		allocs := allocationsFor(t, admin, "fails-once")
		if len(allocs) == 0 {
			return false, nil
		}
		return w.Status.Phase == v1.WorkloadFailed && allocs[0].Status.Phase == v1.AllocFailed, nil
	})
	allocs := allocationsFor(t, admin, "fails-once")
	a := allocs[0]
	if a.Status.ExitCode == nil || *a.Status.ExitCode != 7 {
		t.Errorf("exit code = %v, want 7", a.Status.ExitCode)
	}
	if a.Status.RestartCount != 0 || a.Spec.RestartCount != 0 {
		t.Errorf("restartPolicy Never allocation restarted: status=%d spec=%d", a.Status.RestartCount, a.Spec.RestartCount)
	}
	// The failure is recorded in the incident summary and the diagnosis.
	incident, err := admin.Incident(ctx, "default", "fails-once")
	if err != nil {
		t.Fatalf("incident: %v", err)
	}
	if incident["phase"] != v1.WorkloadFailed {
		t.Errorf("incident phase = %v", incident["phase"])
	}
	hyp, _ := incident["hypotheses"].([]any)
	if len(hyp) == 0 {
		t.Errorf("incident summary has no hypotheses")
	}
	// Output written to stderr was captured. The process runtime merges
	// stdout and stderr into one stream and labels those lines "combined".
	lines, err := admin.WorkloadLogs(ctx, "default", "fails-once", 50)
	if err != nil {
		t.Fatalf("workload logs: %v", err)
	}
	found := false
	for _, l := range lines {
		if strings.Contains(l.Message, "about to fail") && l.Stream == "combined" {
			found = true
		}
	}
	if !found {
		t.Errorf("stderr line not captured as combined stream; lines=%+v", lines)
	}
}

// TestNodeFailureNeedsApprovalToCordon verifies the safety model end to end:
// when a node stops reporting heartbeats the automation engine detects it,
// creates an approval request instead of acting silently, and cordons the
// node only after an operator approves.
func TestNodeFailureNeedsApprovalToCordon(t *testing.T) {
	cfg := testConfig(t, func(c *Config) { c.NodeTimeout = 700 * time.Millisecond })
	_, base := startTestServer(t, cfg)
	ctx := context.Background()
	admin := loginClient(t, base, "admin", testAdminPassword)
	stopAgent := startAgent(t, base, testJoinToken, "node-flaky")

	waitFor(t, 10*time.Second, 100*time.Millisecond, "node Ready", func() (bool, error) {
		n, err := admin.GetNode(ctx, "node-flaky")
		if err != nil {
			return false, err
		}
		return n.Status.Phase == v1.NodeReady, nil
	})

	// Stop the agent: heartbeats stop but the agent leaves workloads running.
	stopAgent()
	waitFor(t, 10*time.Second, 100*time.Millisecond, "node NotReady after heartbeats stop", func() (bool, error) {
		n, err := admin.GetNode(ctx, "node-flaky")
		if err != nil {
			return false, err
		}
		return n.Status.Phase == v1.NodeNotReady, nil
	})

	// The automation engine evaluates every 5 seconds and must create an
	// approval request for cordon-node without touching the node.
	var approval *v1.Approval
	waitFor(t, 25*time.Second, 250*time.Millisecond, "cordon-node approval request", func() (bool, error) {
		list, err := admin.ListApprovals(ctx, v1.ApprovalPending)
		if err != nil {
			return false, err
		}
		for _, ap := range list {
			if ap.Spec.Action == v1.ActionCordonNode && ap.Spec.TargetName == "node-flaky" {
				approval = ap
				return true, nil
			}
		}
		return false, nil
	})
	n, err := admin.GetNode(ctx, "node-flaky")
	if err != nil {
		t.Fatalf("get node: %v", err)
	}
	if n.Spec.Unschedulable {
		t.Fatalf("node was cordoned before the approval was decided")
	}
	if approval.Spec.Observed == "" || approval.Spec.Rationale == "" || approval.Spec.Decision == "" {
		t.Errorf("approval lacks explanation fields: %+v", approval.Spec)
	}

	// A viewer cannot approve.
	if _, err := admin.CreateUser(ctx, sdk.CreateUserRequest{Name: "viewer1", Password: "viewer-pass-1", Role: "viewer"}); err != nil {
		t.Fatalf("create viewer: %v", err)
	}
	viewer := loginClient(t, base, "viewer1", "viewer-pass-1")
	if _, err := viewer.Approve(ctx, approval.Metadata.Name, "should not work"); !isStatus(err, 403) {
		t.Errorf("viewer approve error = %v, want 403", err)
	}

	// Operator approves: the action executes and the node becomes unschedulable.
	decided, err := admin.Approve(ctx, approval.Metadata.Name, "node is down, cordon it")
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if decided.Status.State != v1.ApprovalExecuted {
		t.Errorf("approval state = %s, want executed (result: %s)", decided.Status.State, decided.Status.Result)
	}
	if decided.Status.DecidedBy != "admin" {
		t.Errorf("decidedBy = %q", decided.Status.DecidedBy)
	}
	waitFor(t, 5*time.Second, 100*time.Millisecond, "node cordoned after approval", func() (bool, error) {
		n, err := admin.GetNode(ctx, "node-flaky")
		if err != nil {
			return false, err
		}
		return n.Spec.Unschedulable, nil
	})
	// The action is traceable in the automation history.
	actions, err := admin.ListActions(ctx, "")
	if err != nil {
		t.Fatalf("list actions: %v", err)
	}
	found := false
	for _, a := range actions {
		if a.Spec.Action == v1.ActionCordonNode && a.Spec.TargetName == "node-flaky" && a.Status.State == "executed" {
			found = true
		}
	}
	if !found {
		t.Errorf("executed cordon action not found in history: %+v", actions)
	}
}
