package intelligence

// CapacityPlan describes capacity recommendations.
type CapacityPlan struct {
	CurrentCapacity   float64  `json:"current_capacity"`
	AllocatedCapacity float64  `json:"allocated_capacity"`
	AvailableCapacity float64  `json:"available_capacity"`
	PredictedDemand   float64  `json:"predicted_demand"`
	Headroom          float64  `json:"headroom"`
	Recommendations   []string `json:"recommendations"`
}

// PlanCapacity builds a capacity plan and evidence-based recommendations.
func PlanCapacity(capacity, allocated, predicted float64) CapacityPlan {
	available := capacity - allocated
	headroom := capacity - predicted
	plan := CapacityPlan{
		CurrentCapacity:   capacity,
		AllocatedCapacity: allocated,
		AvailableCapacity: available,
		PredictedDemand:   predicted,
		Headroom:          headroom,
	}
	if headroom < 0 {
		plan.Recommendations = append(plan.Recommendations, "predicted demand exceeds capacity; consider additional capacity")
	}
	if available < capacity*0.1 {
		plan.Recommendations = append(plan.Recommendations, "low available headroom; review workload placement")
	}
	if len(plan.Recommendations) == 0 {
		plan.Recommendations = append(plan.Recommendations, "capacity appears sufficient; continue monitoring")
	}
	return plan
}
