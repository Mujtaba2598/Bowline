package intelligence

import (
	"testing"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/pkg/scheduler"
)

func TestMovingAverageForecast(t *testing.T) {
	d := GrowthDataset(10)
	r := MovingAverageForecast(d.Values, 3, 2)
	if len(r.Values) != 2 {
		t.Fatalf("len %d", len(r.Values))
	}
	if r.Method != "moving_average" {
		t.Fatal("method")
	}
}

func TestExponentialSmoothingForecast(t *testing.T) {
	d := StableDataset(5)
	r := ExponentialSmoothingForecast(d.Values, 0.3, 3)
	for _, v := range r.Values {
		if v != 50 {
			t.Fatalf("got %v", v)
		}
	}
}

func TestHoltForecast(t *testing.T) {
	d := GrowthDataset(10)
	r := HoltForecast(d.Values, 2)
	if len(r.Values) != 2 {
		t.Fatalf("len %d", len(r.Values))
	}
}

func TestRobustAnomaly(t *testing.T) {
	d := StableDataset(10)
	r := RobustAnomaly(d.Values, 95, 3.5)
	if !r.IsAnomaly {
		t.Fatal("expected anomaly")
	}
	r2 := RobustAnomaly(d.Values, 50, 3.5)
	if r2.IsAnomaly {
		t.Fatal("expected not anomaly")
	}
}

func TestAssessResourceRisk(t *testing.T) {
	r := AssessResourceRisk(0.9, 0.8, 0.85)
	if r.Total <= 0 {
		t.Fatal("expected positive risk")
	}
	if len(r.Factors) != 3 {
		t.Fatalf("factors %d", len(r.Factors))
	}
}

func TestPlanCapacity(t *testing.T) {
	p := PlanCapacity(100, 90, 95)
	if len(p.Recommendations) == 0 {
		t.Fatal("expected recommendations")
	}
}

func TestRecommendPlacement(t *testing.T) {
	in := scheduler.Input{Nodes: []*v1.Node{}, Workload: &v1.Workload{Metadata: v1.ObjectMeta{Namespace: "default", Name: "w"}, Spec: v1.WorkloadSpec{}}, Allocation: &v1.Allocation{Metadata: v1.ObjectMeta{Namespace: "default", Name: "w-0"}}}
	rec := RecommendPlacement(in)
	_ = rec
}
