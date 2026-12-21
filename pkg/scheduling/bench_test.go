package scheduling

import (
	"testing"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/pkg/scheduler"
)

func BenchmarkPlacement(b *testing.B) {
	eng := NewEngine()
	nodes := []*v1.Node{
		{APIVersion: v1.APIVersion, Kind: v1.KindNode, Metadata: v1.ObjectMeta{Name: "n1"},
			Status: v1.NodeStatus{Phase: v1.NodeReady, Capacity: v1.ResourceList{CPU: 4000, Memory: 4 << 30},
				Allocatable: v1.ResourceList{CPU: 4000, Memory: 4 << 30}, Runtimes: []v1.RuntimeInfo{{Name: v1.RuntimeProcess, Available: true}},
				HeartbeatAt: time.Now()}},
	}
	workload := &v1.Workload{APIVersion: v1.APIVersion, Kind: v1.KindWorkload, Metadata: v1.ObjectMeta{Name: "web", Namespace: "default"},
		Spec: v1.WorkloadSpec{Runtime: v1.RuntimeProcess, Replicas: 1, Command: []string{"sleep"}, RestartPolicy: v1.RestartAlways,
			Resources: v1.ResourceRequirements{Requests: v1.ResourceList{CPU: 500, Memory: 128 << 20}}}}
	allocation := &v1.Allocation{APIVersion: v1.APIVersion, Kind: v1.KindAllocation, Metadata: v1.ObjectMeta{Name: "web-0", Namespace: "default"},
		Spec: v1.AllocationSpec{Workload: "web", Replica: 0, Runtime: v1.RuntimeProcess,
			Resources: v1.ResourceRequirements{Requests: v1.ResourceList{CPU: 500, Memory: 128 << 20}}}}
	in := scheduler.Input{Now: time.Now(), Nodes: nodes, Workload: workload, Allocation: allocation}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		eng.Place(PlacementRequest{Input: in})
	}
}

func BenchmarkAccountantReserve(b *testing.B) {
	a := NewAccountant(map[string]v1.ResourceList{"n1": {CPU: 1000, Memory: 1000}})
	req := v1.ResourceList{CPU: 10, Memory: 10}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = a.Reserve("n1", req)
		a.CancelReservation("n1", req)
	}
}
