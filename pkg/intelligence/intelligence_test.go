package intelligence

import (
	"math"
	"strings"
	"testing"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

func almost(a, b, eps float64) bool { return math.Abs(a-b) <= eps }

func TestLinearTrendAndPrediction(t *testing.T) {
	values := []float64{10, 20, 30, 40, 50}
	tr := LinearTrend(values)
	if !almost(tr.Slope, 10, 1e-9) || !almost(tr.Intercept, 10, 1e-9) || !almost(tr.R2, 1, 1e-9) {
		t.Fatalf("unexpected trend: %+v", tr)
	}
	next := tr.PredictNext(3)
	for i, want := range []float64{60, 70, 80} {
		if !almost(next[i], want, 1e-9) {
			t.Fatalf("prediction %d: got %v want %v", i, next[i], want)
		}
	}
	// Constant series: slope 0, R2 1.
	flat := LinearTrend([]float64{5, 5, 5, 5})
	if !almost(flat.Slope, 0, 1e-9) || flat.R2 != 1 {
		t.Fatalf("flat trend: %+v", flat)
	}
	// Noisy but rising series.
	noisy := []float64{10, 13, 18, 20, 27, 29, 36, 39, 46}
	nt := LinearTrend(noisy)
	if nt.Slope <= 0 || nt.R2 < 0.9 {
		t.Fatalf("noisy trend: %+v", nt)
	}
}

func TestMedianPercentileMADAndRobustZ(t *testing.T) {
	vals := []float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	if Median(vals) != 5.5 {
		t.Fatalf("median=%v", Median(vals))
	}
	if p := Percentile(vals, 0.95); !almost(p, 9.55, 1e-9) {
		t.Fatalf("p95=%v", p)
	}
	if MAD([]float64{1, 2, 3, 4, 5}) != 1 {
		t.Fatalf("MAD=%v", MAD([]float64{1, 2, 3, 4, 5}))
	}
	// Stable history with an obvious spike gives a high z-score.
	history := []float64{20, 21, 19, 20, 22, 20, 21, 19, 20, 20}
	z := RobustZ(history, 95)
	if z < 5 {
		t.Fatalf("spike z=%v, expected a large value", z)
	}
	if z := RobustZ(history, 20.5); math.Abs(z) > 2 {
		t.Fatalf("normal value z=%v, expected small", z)
	}
	if z := RobustZ([]float64{5, 5, 5}, 5); z != 0 {
		t.Fatalf("constant history z=%v", z)
	}
	if z := RobustZ([]float64{5, 5, 5}, 9); z <= 0 {
		t.Fatalf("constant history with new value should have positive z")
	}
}

func TestSecondsToThreshold(t *testing.T) {
	// Rising 2% per sample from 60%, threshold 90% -> 15 samples away.
	values := make([]float64, 0, 10)
	for i := 0; i < 10; i++ {
		values = append(values, 60+2*float64(i))
	}
	eta, ok := SecondsToThreshold(values, time.Minute, 90)
	if !ok {
		t.Fatalf("expected an eta")
	}
	want := 6 * time.Minute // last sample is 78, 6 steps of 2 -> 90
	if eta != want {
		t.Fatalf("eta=%v want %v", eta, want)
	}
	// Flat series: no exhaustion predicted.
	flat := []float64{50, 50, 50, 50, 50}
	if _, ok := SecondsToThreshold(flat, time.Minute, 90); ok {
		t.Fatalf("flat series must not predict exhaustion")
	}
	// Falling series: no exhaustion.
	falling := []float64{90, 85, 80, 75, 70}
	if _, ok := SecondsToThreshold(falling, time.Minute, 90); ok {
		t.Fatalf("falling series must not predict exhaustion")
	}
	// Already above threshold.
	above := []float64{80, 85, 90, 95, 99}
	if eta, ok := SecondsToThreshold(above, time.Minute, 90); !ok || eta != 0 {
		t.Fatalf("already above threshold: eta=%v ok=%v", eta, ok)
	}
	// Too few samples: no prediction.
	if _, ok := SecondsToThreshold([]float64{1, 2, 3}, time.Minute, 100); ok {
		t.Fatalf("too few samples must not predict")
	}
}

func TestEWMAAndConfidence(t *testing.T) {
	if v := EWMA([]float64{1, 2, 3}, 1); !almost(v, 3, 1e-9) {
		t.Fatalf("alpha=1 should return the last value, got %v", v)
	}
	if v := EWMA([]float64{10, 10, 10}, 0.3); !almost(v, 10, 1e-9) {
		t.Fatalf("constant EWMA=%v", v)
	}
	good := LinearTrend([]float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13})
	bad := LinearTrend([]float64{1, 9, 2, 10, 3, 11, 4, 12, 5, 13, 6, 14, 7})
	if ConfidenceFromTrend(good) <= ConfidenceFromTrend(bad) {
		t.Fatalf("good fit should have higher confidence: %v vs %v", ConfidenceFromTrend(good), ConfidenceFromTrend(bad))
	}
	short := LinearTrend([]float64{1})
	if ConfidenceFromTrend(short) > 0.2 {
		t.Fatalf("short series confidence too high: %v", ConfidenceFromTrend(short))
	}
}

func TestAnalyzeFragmentation(t *testing.T) {
	nodes := []*v1.Node{
		mkNode("n-frag", 4000, 4<<30, v1.NodeReady),
		mkNode("n-full", 1000, 1<<30, v1.NodeReady),
		mkNode("n-down", 4000, 4<<30, v1.NodeNotReady),
	}
	// n-frag: 3800m CPU used, 0 memory used => free 200m CPU, 4Gi memory:
	// memory is stranded because CPU cannot fit the 250m unit.
	allocs := []*v1.Allocation{
		mkAlloc("a", "w", "n-frag", 3800, 0, v1.AllocRunning),
		mkAlloc("b", "w", "n-full", 800, 100<<20, v1.AllocRunning),
		mkAlloc("c", "w", "n-down", 0, 0, v1.AllocRunning),
	}
	rep := AnalyzeFragmentation(nodes, allocs, DefaultUnit)
	if rep.ReadyNodes != 2 {
		t.Fatalf("ready nodes=%d", rep.ReadyNodes)
	}
	if rep.StrandedMemory != 4<<30+(1<<30-100<<20) {
		t.Fatalf("stranded memory=%d", rep.StrandedMemory)
	}
	if rep.StrandedCPU != 0 {
		t.Fatalf("stranded cpu=%d", rep.StrandedCPU)
	}
	if rep.FragmentedNodes != 2 {
		t.Fatalf("fragmented nodes=%d", rep.FragmentedNodes)
	}
	// Both nodes have memory that cannot be used by the unit because CPU is too small.
	if rep.StrandedMemoryPercent != 100 {
		t.Fatalf("stranded memory percent=%v (want 100)", rep.StrandedMemoryPercent)
	}
}

func TestAssessRisk(t *testing.T) {
	now := time.Now()
	node := mkNode("n1", 4000, 4<<30, v1.NodeReady)
	node.Status.Usage = v1.NodeUsage{CPUPercent: 30, MemoryPercent: 40}
	node.Status.Runtimes = []v1.RuntimeInfo{{Name: v1.RuntimeProcess, Available: true}}
	w := &v1.Workload{}
	w.Metadata.Name = "api"
	w.Metadata.Namespace = "default"
	w.Spec.Replicas = 1
	w.Spec.Runtime = v1.RuntimeProcess
	w.Spec.Resources.Requests = v1.ResourceList{CPU: 200, Memory: 64 << 20}

	report := AssessRisk(w, nil, []*v1.Node{node}, now, true)
	if report.Proposed != true || report.Score <= 0 || report.Level == "" {
		t.Fatalf("unexpected report: %+v", report)
	}
	if report.Observed == "" || report.Decision == "" || report.Rationale == "" || report.Uncertainty == "" || len(report.Evidence) == 0 {
		t.Fatalf("decision record is incomplete: %+v", report)
	}
	foundSingle := false
	for _, f := range report.Factors {
		if f.Name == "single-replica" {
			foundSingle = true
		}
	}
	if !foundSingle {
		t.Fatalf("single replica factor missing: %+v", report.Factors)
	}
	// A redundant, well-configured workload on 3 idle nodes must score lower.
	w.Spec.Replicas = 3
	w.Spec.Resources.Limits = v1.ResourceList{CPU: 500, Memory: 128 << 20}
	w.Spec.HealthCheck = &v1.HealthCheck{Type: "process"}
	nodes := []*v1.Node{
		mkNode("a", 8000, 8<<30, v1.NodeReady),
		mkNode("b", 8000, 8<<30, v1.NodeReady),
		mkNode("c", 8000, 8<<30, v1.NodeReady),
	}
	for _, n := range nodes {
		n.Status.Usage = v1.NodeUsage{CPUPercent: 20, MemoryPercent: 20}
		n.Status.Runtimes = []v1.RuntimeInfo{{Name: v1.RuntimeProcess, Available: true}}
	}
	var allocs []*v1.Allocation
	for i, name := range []string{"a", "b", "c"} {
		a := mkAlloc("api-"+name, "api", name, 200, 64<<20, v1.AllocRunning)
		a.Spec.Replica = int32(i)
		allocs = append(allocs, a)
	}
	good := AssessRisk(w, allocs, nodes, now, false)
	if good.Score >= report.Score {
		t.Fatalf("well-configured 3-replica workload scored %.1f vs single replica %.1f", good.Score, report.Score)
	}
	if good.Level != "low" {
		t.Fatalf("expected low risk, got %s (%+v)", good.Level, good.Factors)
	}
	// All replicas on one node must raise the score and add a factor.
	colocated := []*v1.Allocation{
		mkAlloc("api-0", "api", "a", 200, 64<<20, v1.AllocRunning),
		mkAlloc("api-1", "api", "a", 200, 64<<20, v1.AllocRunning),
		mkAlloc("api-2", "api", "a", 200, 64<<20, v1.AllocRunning),
	}
	bad := AssessRisk(w, colocated, nodes, now, false)
	if bad.Score <= good.Score {
		t.Fatalf("colocated score %.1f should exceed spread score %.1f", bad.Score, good.Score)
	}
	found := false
	for _, f := range bad.Factors {
		if f.Name == "replica-colocation" {
			found = true
		}
	}
	if !found {
		t.Fatalf("colocation factor missing: %+v", bad.Factors)
	}
}

func TestDiagnoseAndIncidentSummary(t *testing.T) {
	now := time.Now()
	node := mkNode("n1", 4000, 4<<30, v1.NodeReady)
	node.Status.Usage = v1.NodeUsage{MemoryPercent: 95, CPUPercent: 50}
	code := 137
	a := mkAlloc("api-0", "api", "n1", 100, 64<<20, v1.AllocFailed)
	a.Status.ExitCode = &code
	a.Status.FailureReason = "ExitNonZero"
	a.Spec.RestartCount = 4
	hyps := DiagnoseAllocationFailure(a, node, now)
	if len(hyps) < 2 {
		t.Fatalf("expected multiple hypotheses, got %+v", hyps)
	}
	foundOOM := false
	for _, h := range hyps {
		if strings.Contains(strings.ToLower(h.Cause), "memory") && h.Confidence >= 0.5 {
			foundOOM = true
		}
	}
	if !foundOOM {
		t.Fatalf("expected memory hypothesis: %+v", hyps)
	}
	// NodeLost case.
	lost := mkAlloc("api-1", "api", "n2", 100, 64<<20, v1.AllocLost)
	lost.Status.FailureReason = "NodeLost"
	hyps = DiagnoseAllocationFailure(lost, nil, now)
	if len(hyps) == 0 || !strings.Contains(hyps[0].Cause, "unreachable") {
		t.Fatalf("expected node unreachable hypothesis: %+v", hyps)
	}

	w := &v1.Workload{}
	w.Metadata.Name = "api"
	w.Metadata.Namespace = "default"
	w.Spec.Replicas = 2
	w.Status.Phase = v1.WorkloadDegraded
	w.Status.Message = "1 of 2 replicas running"
	events := []v1.Event{
		{Type: v1.EventWarning, Reason: "AllocationFailed", Message: "api-0 exited with code 137", Kind: v1.KindAllocation, Namespace: "default", Name: "api-0", Timestamp: now.Add(-2 * time.Minute)},
		{Type: v1.EventNormal, Reason: "Scheduled", Message: "api-0 scheduled", Kind: v1.KindAllocation, Namespace: "default", Name: "api-0", Timestamp: now.Add(-3 * time.Minute)},
		{Type: v1.EventWarning, Reason: "Unrelated", Message: "other workload", Kind: v1.KindAllocation, Namespace: "default", Name: "other-0", Timestamp: now.Add(-time.Minute)},
	}
	sum := SummarizeIncident(w, []*v1.Allocation{a}, []*v1.Node{node}, events, now)
	if len(sum.Facts) == 0 || len(sum.Hypotheses) == 0 || len(sum.Timeline) != 2 {
		t.Fatalf("incident summary incomplete: %+v", sum)
	}
	if !strings.Contains(sum.Timeline[0], "Scheduled") {
		t.Fatalf("timeline not chronological: %v", sum.Timeline)
	}
	if sum.Uncertainty == "" {
		t.Fatalf("uncertainty missing")
	}
}

func mkNode(name string, cpu, mem int64, phase string) *v1.Node {
	n := &v1.Node{}
	n.Metadata.Name = name
	n.Status = v1.NodeStatus{Phase: phase, Capacity: v1.ResourceList{CPU: cpu, Memory: mem}, Allocatable: v1.ResourceList{CPU: cpu, Memory: mem}}
	return n
}

func mkAlloc(name, workload, node string, cpu, mem int64, phase string) *v1.Allocation {
	a := &v1.Allocation{}
	a.Metadata.Name = name
	a.Metadata.Namespace = "default"
	a.Spec = v1.AllocationSpec{Workload: workload, Node: node, Runtime: v1.RuntimeProcess, Resources: v1.ResourceRequirements{Requests: v1.ResourceList{CPU: cpu, Memory: mem}}, RestartPolicy: v1.RestartAlways}
	a.Status.Phase = phase
	return a
}
