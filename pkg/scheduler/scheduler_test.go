package scheduler

import (
	"strings"
	"testing"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

func mkNode(name string, cpu, mem int64, labels map[string]string, runtimes ...string) *v1.Node {
	n := &v1.Node{}
	n.APIVersion = v1.APIVersion
	n.Kind = v1.KindNode
	n.Metadata.Name = name
	n.Metadata.Labels = labels
	n.Spec.Labels = labels
	rt := []v1.RuntimeInfo{}
	for _, r := range runtimes {
		rt = append(rt, v1.RuntimeInfo{Name: r, Available: true})
	}
	n.Status = v1.NodeStatus{
		Phase:       v1.NodeReady,
		Capacity:    v1.ResourceList{CPU: cpu, Memory: mem},
		Allocatable: v1.ResourceList{CPU: cpu, Memory: mem},
		Runtimes:    rt,
		HeartbeatAt: time.Now(),
	}
	return n
}

func mkWorkload(name string, replicas int32, cpu, mem int64) *v1.Workload {
	w := &v1.Workload{}
	w.APIVersion = v1.APIVersion
	w.Kind = v1.KindWorkload
	w.Metadata.Name = name
	w.Metadata.Namespace = "default"
	w.Spec = v1.WorkloadSpec{
		Runtime:       v1.RuntimeProcess,
		Replicas:      replicas,
		Command:       []string{"sleep"},
		RestartPolicy: v1.RestartAlways,
		Resources:     v1.ResourceRequirements{Requests: v1.ResourceList{CPU: cpu, Memory: mem}},
	}
	return w
}

func mkAlloc(name, workload, node string, replica int32, cpu, mem int64, phase string) *v1.Allocation {
	a := &v1.Allocation{}
	a.APIVersion = v1.APIVersion
	a.Kind = v1.KindAllocation
	a.Metadata.Name = name
	a.Metadata.Namespace = "default"
	a.Spec = v1.AllocationSpec{
		Workload:      workload,
		Node:          node,
		Replica:       replica,
		Runtime:       v1.RuntimeProcess,
		Resources:     v1.ResourceRequirements{Requests: v1.ResourceList{CPU: cpu, Memory: mem}},
		RestartPolicy: v1.RestartAlways,
	}
	a.Status.Phase = phase
	return a
}

func pendingFor(w *v1.Workload, replica int32) *v1.Allocation {
	a := mkAlloc(w.Metadata.Name+"-"+string(rune('0'+replica)), w.Metadata.Name, "", replica, w.Spec.Resources.Requests.CPU, w.Spec.Resources.Requests.Memory, v1.AllocPending)
	return a
}

func TestSelectsNodeWithEnoughCapacity(t *testing.T) {
	nodes := []*v1.Node{mkNode("n1", 1000, 1<<30, nil, v1.RuntimeProcess), mkNode("n2", 2000, 2<<30, nil, v1.RuntimeProcess)}
	w := mkWorkload("web", 1, 1500, 128<<20)
	a := pendingFor(w, 0)
	res := Schedule(Input{Now: time.Now(), Nodes: nodes, Workload: w, Allocation: a})
	if !res.Scheduled || res.Node != "n2" {
		t.Fatalf("expected n2, got %+v", res)
	}
	if len(res.Candidates) != 2 || len(res.Reason) == 0 {
		t.Fatalf("decision must explain all candidates: %+v", res)
	}
	// n1 must be filtered for insufficient CPU with a specific reason.
	for _, c := range res.Candidates {
		if c.Node == "n1" && (!c.Filtered || !strings.Contains(c.FilterReason, "insufficient resources")) {
			t.Fatalf("n1 candidate: %+v", c)
		}
	}
}

func TestHardConstraints(t *testing.T) {
	nodes := []*v1.Node{
		mkNode("small", 100, 1<<30, map[string]string{"zone": "a", "disk": "ssd"}, v1.RuntimeProcess, v1.RuntimeDocker),
		mkNode("cordoned", 8000, 8<<30, map[string]string{"zone": "a"}, v1.RuntimeProcess),
		mkNode("nodocker", 8000, 8<<30, map[string]string{"zone": "b"}, v1.RuntimeProcess),
		mkNode("zoned", 8000, 8<<30, map[string]string{"zone": "b", "disk": "ssd"}, v1.RuntimeDocker),
		mkNode("notready", 8000, 8<<30, map[string]string{"zone": "b"}, v1.RuntimeDocker),
	}
	nodes[1].Spec.Unschedulable = true
	nodes[4].Status.Phase = v1.NodeNotReady

	w := mkWorkload("db", 1, 200, 64<<20)
	w.Spec.Runtime = v1.RuntimeDocker
	w.Spec.Image = "postgres:16"
	w.Spec.NodeSelector = map[string]string{"disk": "ssd"}
	a := pendingFor(w, 0)
	a.Spec.Runtime = v1.RuntimeDocker
	res := Schedule(Input{Now: time.Now(), Nodes: nodes, Workload: w, Allocation: a})
	if !res.Scheduled || res.Node != "zoned" {
		t.Fatalf("expected zoned, got %+v", res)
	}
	reasons := map[string]string{}
	for _, c := range res.Candidates {
		reasons[c.Node] = c.FilterReason
	}
	checks := map[string]string{
		"small":    "insufficient resources",
		"cordoned": "cordoned",
		"nodocker": "runtime \"docker\" is not available",
		"notready": "not ready",
	}
	for node, want := range checks {
		if !strings.Contains(reasons[node], want) {
			t.Errorf("%s: reason %q does not contain %q", node, reasons[node], want)
		}
	}
}

func TestSpreadReplicasAcrossNodesByDefault(t *testing.T) {
	nodes := []*v1.Node{
		mkNode("n1", 4000, 4<<30, nil, v1.RuntimeProcess),
		mkNode("n2", 4000, 4<<30, nil, v1.RuntimeProcess),
		mkNode("n3", 4000, 4<<30, nil, v1.RuntimeProcess),
	}
	w := mkWorkload("web", 3, 500, 128<<20)
	// Replica 0 is on n1, replica 1 is on n2; replica 2 is pending.
	existing := []*v1.Allocation{
		mkAlloc("web-0", "web", "n1", 0, 500, 128<<20, v1.AllocRunning),
		mkAlloc("web-1", "web", "n2", 1, 500, 128<<20, v1.AllocRunning),
	}
	a := pendingFor(w, 2)
	res := Schedule(Input{Now: time.Now(), Nodes: nodes, Allocations: existing, Workload: w, Allocation: a})
	if !res.Scheduled || res.Node != "n3" {
		t.Fatalf("expected spread to n3, got %s (%+v)", res.Node, res.Candidates)
	}
}

func TestRequiredAntiAffinityFilters(t *testing.T) {
	nodes := []*v1.Node{
		mkNode("n1", 4000, 4<<30, map[string]string{"zone": "a"}, v1.RuntimeProcess),
		mkNode("n2", 4000, 4<<30, map[string]string{"zone": "a"}, v1.RuntimeProcess),
		mkNode("n3", 4000, 4<<30, map[string]string{"zone": "b"}, v1.RuntimeProcess),
	}
	w := mkWorkload("cache", 2, 500, 128<<20)
	w.Spec.Affinity = &v1.Affinity{AntiAffinity: &v1.AntiAffinity{TopologyKey: "zone", Required: true}}
	existing := []*v1.Allocation{mkAlloc("cache-0", "cache", "n1", 0, 500, 128<<20, v1.AllocRunning)}
	a := pendingFor(w, 1)
	res := Schedule(Input{Now: time.Now(), Nodes: nodes, Allocations: existing, Workload: w, Allocation: a})
	if !res.Scheduled || res.Node != "n3" {
		t.Fatalf("expected n3 in zone b, got %s", res.Node)
	}
	// With both zones used, scheduling must fail with a clear reason.
	existing = append(existing, mkAlloc("cache-x", "cache", "n3", 9, 500, 128<<20, v1.AllocRunning))
	res = Schedule(Input{Now: time.Now(), Nodes: nodes, Allocations: existing, Workload: w, Allocation: a})
	if res.Scheduled || !strings.Contains(res.Reason, "anti-affinity") {
		t.Fatalf("expected anti-affinity failure, got %+v", res)
	}
}

func TestBinpackPrefersFullerNode(t *testing.T) {
	nodes := []*v1.Node{
		mkNode("n1", 4000, 4<<30, nil, v1.RuntimeProcess),
		mkNode("n2", 4000, 4<<30, nil, v1.RuntimeProcess),
	}
	// n1 is already half full.
	existing := []*v1.Allocation{mkAlloc("other-0", "other", "n1", 0, 2000, 2<<30, v1.AllocRunning)}
	w := mkWorkload("batch", 1, 500, 128<<20)
	w.Spec.SchedulingStrategy = v1.StrategyBinpack
	a := pendingFor(w, 0)
	res := Schedule(Input{Now: time.Now(), Nodes: nodes, Allocations: existing, Workload: w, Allocation: a})
	if !res.Scheduled || res.Node != "n1" {
		t.Fatalf("binpack should choose n1, got %s", res.Node)
	}
	// Balanced strategy prefers the emptier node.
	w.Spec.SchedulingStrategy = v1.StrategyBalanced
	res = Schedule(Input{Now: time.Now(), Nodes: nodes, Allocations: existing, Workload: w, Allocation: a})
	if !res.Scheduled || res.Node != "n2" {
		t.Fatalf("balanced should choose n2, got %s", res.Node)
	}
}

func TestDeterministicAndInputNotMutated(t *testing.T) {
	nodes := []*v1.Node{
		mkNode("b-node", 4000, 4<<30, nil, v1.RuntimeProcess),
		mkNode("a-node", 4000, 4<<30, nil, v1.RuntimeProcess),
	}
	w := mkWorkload("web", 1, 500, 128<<20)
	a := pendingFor(w, 0)
	in := Input{Now: time.Now(), Nodes: nodes, Workload: w, Allocation: a}
	first := Schedule(in)
	for i := 0; i < 25; i++ {
		again := Schedule(in)
		if again.Node != first.Node || again.Reason != first.Reason {
			t.Fatalf("non-deterministic: %q vs %q", again.Node, first.Node)
		}
	}
	if first.Node != "a-node" {
		t.Fatalf("tie-break should pick a-node, got %s", first.Node)
	}
	if a.Spec.Node != "" {
		t.Fatalf("input allocation was mutated")
	}
}

func TestNoNodes(t *testing.T) {
	w := mkWorkload("web", 1, 500, 128<<20)
	a := pendingFor(w, 0)
	res := Schedule(Input{Now: time.Now(), Workload: w, Allocation: a})
	if res.Scheduled || !strings.Contains(res.Reason, "no nodes") {
		t.Fatalf("unexpected: %+v", res)
	}
}

func TestPredictiveReservationUsesForecast(t *testing.T) {
	nodes := []*v1.Node{
		mkNode("n1", 1000, 1<<30, nil, v1.RuntimeProcess),
		mkNode("n2", 1000, 1<<30, nil, v1.RuntimeProcess),
	}
	// n1 already uses 700m; a 200m request would fit on both nodes, but the
	// forecast says the workload needs 400m, which only fits on n2.
	existing := []*v1.Allocation{mkAlloc("other", "other", "n1", 0, 700, 100<<20, v1.AllocRunning)}
	w := mkWorkload("web", 1, 200, 100<<20)
	a := pendingFor(w, 0)
	in := Input{
		Now: time.Now(), Nodes: nodes, Allocations: existing, Workload: w, Allocation: a,
		PredictedDemand: map[string]v1.ResourceList{"default/web": {CPU: 400, Memory: 100 << 20}},
	}
	res := Schedule(in)
	if !res.Scheduled || res.Node != "n2" {
		t.Fatalf("predictive reservation should select n2, got %+v", res)
	}
	if !strings.Contains(res.Reason, "predictive reservation") {
		t.Fatalf("reason must mention predictive reservation: %s", res.Reason)
	}
}
