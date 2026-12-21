package intelligence

import (
	"github.com/Mujtaba2598/Bowline/pkg/scheduler"
)

// SchedulingRecommendation is a non-executing placement recommendation.
type SchedulingRecommendation struct {
	RecommendedNode string   `json:"recommended_node"`
	Alternatives    []string `json:"alternatives"`
	Explanation     string   `json:"explanation"`
	Confidence      float64  `json:"confidence"`
}

// RecommendPlacement evaluates scheduling alternatives without executing.
func RecommendPlacement(in scheduler.Input) SchedulingRecommendation {
	res := scheduler.Schedule(in)
	rec := SchedulingRecommendation{Confidence: 0.5}
	if res.Scheduled {
		rec.RecommendedNode = res.Node
		rec.Explanation = res.Reason
	} else {
		rec.Explanation = res.Reason
	}
	return rec
}
