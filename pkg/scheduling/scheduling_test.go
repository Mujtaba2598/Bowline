package scheduling

import (
	"testing"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/pkg/scheduler"
)

func TestAccountantReserveCommitRelease(t *testing.T) {
	a := NewAccountant(map[string]v1.ResourceList{"n1": {CPU: 1000, Memory: 1000}})
	if err := a.Reserve("n1", v1.ResourceList{CPU: 500, Memory: 500}); err != nil {
		t.Fatal(err)
	}
	if err := a.Reserve("n1", v1.ResourceList{CPU: 600, Memory: 600}); err == nil {
		t.Fatal("expected insufficient capacity")
	}
	a.Commit("n1", v1.ResourceList{CPU: 500, Memory: 500})
	a.CancelReservation("n1", v1.ResourceList{CPU: 500, Memory: 500})
	avail, _ := a.Available("n1")
	if avail.CPU != 500 || avail.Memory != 500 {
		t.Fatalf("avail %+v", avail)
	}
	a.Release("n1", v1.ResourceList{CPU: 500, Memory: 500})
	avail, _ = a.Available("n1")
	if avail.CPU != 1000 || avail.Memory != 1000 {
		t.Fatalf("avail after release %+v", avail)
	}
}

func TestPlacementIdempotencyWithRealInput(t *testing.T) {
	eng := NewEngine()
	in := scheduler.Input{
		Nodes: []*v1.Node{
			{APIVersion: v1.APIVersion, Kind: v1.KindNode, Metadata: v1.ObjectMeta{Name: "n1"},
				Status: v1.NodeStatus{Phase: v1.NodeReady, Capacity: v1.ResourceList{CPU: 4000, Memory: 4 << 30},
					Allocatable: v1.ResourceList{CPU: 4000, Memory: 4 << 30}, Runtimes: []v1.RuntimeInfo{{Name: v1.RuntimeProcess, Available: true}},
					HeartbeatAt: time.Now()}},
		},
		Workload: &v1.Workload{
			APIVersion: v1.APIVersion, Kind: v1.KindWorkload,
			Metadata: v1.ObjectMeta{Namespace: "default", Name: "w"},
			Spec: v1.WorkloadSpec{Runtime: v1.RuntimeProcess, Replicas: 1, Command: []string{"sleep"}, RestartPolicy: v1.RestartAlways,
				Resources: v1.ResourceRequirements{Requests: v1.ResourceList{CPU: 500, Memory: 128 << 20}}},
		},
		Allocation: &v1.Allocation{
			APIVersion: v1.APIVersion, Kind: v1.KindAllocation,
			Metadata: v1.ObjectMeta{Namespace: "default", Name: "w-0"},
			Spec: v1.AllocationSpec{Workload: "w", Replica: 0, Runtime: v1.RuntimeProcess,
				Resources: v1.ResourceRequirements{Requests: v1.ResourceList{CPU: 500, Memory: 128 << 20}}},
		},
		Now: time.Now(),
	}
	r1 := eng.Place(PlacementRequest{Input: in, IdempotencyKey: "k1"})
	r2 := eng.Place(PlacementRequest{Input: in, IdempotencyKey: "k1"})
	if r1.Explanation != r2.Explanation {
		t.Fatalf("idempotency failed: %q vs %q", r1.Explanation, r2.Explanation)
	}
}
