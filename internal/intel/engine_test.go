package intel

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/eventbus"
	"github.com/Mujtaba2598/Bowline/internal/storage"
)

func testEngine(t *testing.T) (*Engine, *storage.Store) {
	t.Helper()
	store, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(store, eventbus.New(store, logger), logger), store
}

func seedCluster(t *testing.T, ctx context.Context, store *storage.Store) {
	t.Helper()
	now := time.Now().UTC()
	node := &v1.Node{
		TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindNode},
		Metadata: v1.ObjectMeta{Name: "node-1", Labels: map[string]string{"zone": "a"}},
		Spec:     v1.NodeSpec{Cluster: v1.DefaultCluster, Labels: map[string]string{"zone": "a"}},
		Status: v1.NodeStatus{
			Phase: v1.NodeReady, HeartbeatAt: now, RegisteredAt: now,
			Capacity: v1.ResourceList{CPU: 4000, Memory: 4 << 30}, Allocatable: v1.ResourceList{CPU: 3800, Memory: 3 << 30},
			Runtimes: []v1.RuntimeInfo{{Name: v1.RuntimeProcess, Available: true, Version: "linux/amd64"}},
		},
	}
	if err := storage.Nodes.Create(ctx, store, node); err != nil {
		t.Fatalf("create node: %v", err)
	}
	wl := &v1.Workload{
		TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindWorkload},
		Metadata: v1.ObjectMeta{Name: "web", Namespace: v1.DefaultNamespace},
		Spec: v1.WorkloadSpec{
			Runtime: v1.RuntimeProcess, Command: []string{"sleep", "3600"}, Replicas: 2, RestartPolicy: v1.RestartAlways,
			Resources: v1.ResourceRequirements{Requests: v1.ResourceList{CPU: 200, Memory: 64 << 20}, Limits: v1.ResourceList{CPU: 200, Memory: 64 << 20}},
		},
	}
	if err := storage.Workloads.Create(ctx, store, wl); err != nil {
		t.Fatalf("create workload: %v", err)
	}
	for slot := 0; slot < 2; slot++ {
		alloc := &v1.Allocation{
			TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindAllocation},
			Metadata: v1.ObjectMeta{Name: "web-" + string(rune('0'+slot)), Namespace: v1.DefaultNamespace},
			Spec: v1.AllocationSpec{
				Workload: "web", Node: "node-1", Replica: int32(slot), Runtime: v1.RuntimeProcess,
				Command: []string{"sleep", "3600"}, RestartPolicy: v1.RestartAlways,
				Resources: v1.ResourceRequirements{Requests: v1.ResourceList{CPU: 200, Memory: 64 << 20}},
			},
			Status: v1.AllocationStatus{Phase: v1.AllocRunning},
		}
		if err := storage.Allocations.Create(ctx, store, alloc); err != nil {
			t.Fatalf("create allocation: %v", err)
		}
	}
	// 20 node samples over the last ~10 minutes with a rising CPU trend.
	var samples []v1.MetricSample
	for i := 0; i < 20; i++ {
		ts := now.Add(-time.Duration(20-i) * 30 * time.Second)
		samples = append(samples, v1.MetricSample{
			Timestamp: ts, Kind: "node", Name: "node-1",
			CPUUsedMilli: int64(200 + i*60), MemoryUsedBytes: int64((1 << 30) + i*10<<20),
			CPUPercent: 5 + float64(i)*1.5, MemoryPercent: 25 + float64(i)*0.5,
			CPURequestMilli: 400, MemoryRequestBytes: 128 << 20,
		})
	}
	for i := 0; i < 10; i++ {
		ts := now.Add(-time.Duration(10-i) * 30 * time.Second)
		samples = append(samples,
			v1.MetricSample{Timestamp: ts, Kind: "allocation", Name: "web-0", Namespace: v1.DefaultNamespace, CPUUsedMilli: int64(50 + i*20), MemoryUsedBytes: 40 << 20, CPUPercent: 20, MemoryPercent: 50},
			v1.MetricSample{Timestamp: ts, Kind: "allocation", Name: "web-1", Namespace: v1.DefaultNamespace, CPUUsedMilli: int64(50 + i*20), MemoryUsedBytes: 40 << 20, CPUPercent: 20, MemoryPercent: 50},
		)
	}
	if err := store.AppendSamples(ctx, samples); err != nil {
		t.Fatalf("append samples: %v", err)
	}
}

func TestRefreshProducesForecastsAndRecommendations(t *testing.T) {
	eng, store := testEngine(t)
	ctx := context.Background()
	seedCluster(t, ctx, store)

	if err := eng.Refresh(ctx); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	a := eng.Assessment(ctx)
	if a.GeneratedAt.IsZero() {
		t.Fatalf("assessment has no timestamp")
	}
	if a.LastError != "" {
		t.Fatalf("assessment error: %s", a.LastError)
	}
	if len(a.NodeForecasts) != 1 || a.NodeForecasts[0].Node != "node-1" {
		t.Fatalf("node forecasts = %+v", a.NodeForecasts)
	}
	nf := a.NodeForecasts[0]
	if nf.Samples == 0 {
		t.Errorf("expected node forecast samples, got 0")
	}
	if nf.CPUTrend.Samples == 0 || nf.CPUTrend.PerMinute <= 0 {
		t.Errorf("expected a rising CPU trend, got %+v", nf.CPUTrend)
	}
	if a.Fragmentation.ReadyNodes != 1 {
		t.Errorf("fragmentation ready nodes = %d", a.Fragmentation.ReadyNodes)
	}
	// Recommendations are persisted with stable deterministic names.
	recs, err := storage.Recommendations.List(ctx, store, "")
	if err != nil {
		t.Fatalf("list recommendations: %v", err)
	}
	for _, r := range recs {
		if r.Spec.Observed == "" || r.Spec.Decision == "" || r.Spec.Rationale == "" {
			t.Errorf("recommendation %s is missing explanation fields: %+v", r.Metadata.Name, r.Spec)
		}
		if len(r.Spec.Evidence) == 0 {
			t.Errorf("recommendation %s has no evidence", r.Metadata.Name)
		}
		if r.Spec.Confidence < 0 || r.Spec.Confidence > 1 {
			t.Errorf("recommendation %s confidence out of range: %v", r.Metadata.Name, r.Spec.Confidence)
		}
		if r.Metadata.Name == "" || len(r.Metadata.Name) < 5 || r.Metadata.Name[:4] != "rec-" {
			t.Errorf("recommendation name %q does not follow rec-<hash>", r.Metadata.Name)
		}
	}
	// A second refresh must be idempotent for recommendation identity.
	if err := eng.Refresh(ctx); err != nil {
		t.Fatalf("second refresh: %v", err)
	}
	recs2, _ := storage.Recommendations.List(ctx, store, "")
	seen := map[string]int{}
	for _, r := range recs2 {
		seen[r.Metadata.Name]++
		if seen[r.Metadata.Name] > 1 {
			t.Errorf("duplicate recommendation %s after refresh", r.Metadata.Name)
		}
	}
}

func TestDemandForecastUsesObservedUsage(t *testing.T) {
	eng, store := testEngine(t)
	ctx := context.Background()
	seedCluster(t, ctx, store)
	if err := eng.Refresh(ctx); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	a := eng.Assessment(ctx)
	if len(a.WorkloadDemand) != 1 || a.WorkloadDemand[0].Workload != "web" {
		t.Fatalf("workload demand = %+v, want one entry for web", a.WorkloadDemand)
	}
	wd := a.WorkloadDemand[0]
	if wd.Samples != 20 || wd.ForecastCPUMilli <= wd.RequestCPUMilli {
		t.Errorf("demand forecast = %+v, want 20 samples and a CPU forecast above the 200m request", wd)
	}
	// Usage rises to ~230m, so the predictive reservation for default/web
	// exceeds the declared 200m CPU request.
	demand := eng.DemandForecast(ctx)
	res, ok := demand["default/web"]
	if !ok || res.CPU <= 200 {
		t.Errorf("demand forecast map = %+v, want default/web CPU above 200m", demand)
	}
	if res.Memory != 0 {
		t.Errorf("memory forecast %d should stay absent because usage is below the 64MiB request", res.Memory)
	}
}

func TestFragmentationReport(t *testing.T) {
	eng, store := testEngine(t)
	ctx := context.Background()
	seedCluster(t, ctx, store)
	rep, err := eng.Fragmentation(ctx)
	if err != nil {
		t.Fatalf("fragmentation: %v", err)
	}
	if rep.ReadyNodes != 1 || len(rep.Nodes) != 1 {
		t.Fatalf("nodes = %d, ready = %d", len(rep.Nodes), rep.ReadyNodes)
	}
	n := rep.Nodes[0]
	if n.Free.CPU != 3800-400 || n.Free.Memory != (3<<30)-(128<<20) {
		t.Errorf("free capacity = %+v", n.Free)
	}
	// One node with plenty of free CPU and memory cannot fragment.
	if n.Fragmented {
		t.Errorf("an almost-empty node must not be reported as fragmented: %+v", n)
	}
}

func TestTwinSimulationDoesNotMutateState(t *testing.T) {
	eng, store := testEngine(t)
	ctx := context.Background()
	seedCluster(t, ctx, store)
	nodesBefore, _ := storage.Nodes.List(ctx, store, "")
	allocsBefore, _ := storage.Allocations.List(ctx, store, "")

	replicas := int32(4)
	res, err := eng.Twin(ctx, TwinRequest{Changes: []TwinChange{
		{Op: "add-node", Name: "sim-node-2", Capacity: &v1.ResourceList{CPU: 4000, Memory: 4 << 30}},
		{Op: "scale-workload", Name: "web", Replicas: &replicas},
	}})
	if err != nil {
		t.Fatalf("twin: %v", err)
	}
	if res.Applied {
		t.Errorf("twin result claims changes were applied")
	}
	if res.After.ReadyNodes != res.Before.ReadyNodes+1 {
		t.Errorf("after ready nodes = %d, before = %d", res.After.ReadyNodes, res.Before.ReadyNodes)
	}
	if len(res.Changes) != 2 {
		t.Errorf("changes = %v", res.Changes)
	}
	if res.Uncertainty == "" || len(res.Assumptions) == 0 {
		t.Errorf("twin result must state assumptions and uncertainty")
	}
	nodesAfter, _ := storage.Nodes.List(ctx, store, "")
	allocsAfter, _ := storage.Allocations.List(ctx, store, "")
	if len(nodesAfter) != len(nodesBefore) || len(allocsAfter) != len(allocsBefore) {
		t.Errorf("twin mutated stored state: nodes %d->%d, allocations %d->%d", len(nodesBefore), len(nodesAfter), len(allocsBefore), len(allocsAfter))
	}

	// Invalid changes are rejected with a clear error.
	if _, err := eng.Twin(ctx, TwinRequest{Changes: []TwinChange{{Op: "scale-workload", Name: "missing", Replicas: &replicas}}}); err == nil {
		t.Errorf("expected an error for scaling a missing workload")
	}
	if _, err := eng.Twin(ctx, TwinRequest{Changes: []TwinChange{{Op: "remove-node", Node: "nope"}}}); err == nil {
		t.Errorf("expected an error for removing a missing node")
	}
}
