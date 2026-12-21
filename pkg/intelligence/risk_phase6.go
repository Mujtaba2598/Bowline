package intelligence

import "fmt"

// Phase6RiskFactor is one component of a risk score.
type Phase6RiskFactor struct {
	Name   string  `json:"name"`
	Value  float64 `json:"value"`
	Weight float64 `json:"weight"`
	Score  float64 `json:"score"`
	Reason string  `json:"reason"`
}

// Phase6RiskAssessment is an explainable risk result.
type Phase6RiskAssessment struct {
	Total   float64            `json:"total"`
	Factors []Phase6RiskFactor `json:"factors"`
	Note    string             `json:"note"`
}

// AssessResourceRisk computes a heuristic risk score from utilization.
// Weights are documented and sum to 1. Not a calibrated probability.
func AssessResourceRisk(cpuUtil, memUtil, forecastCPU float64) Phase6RiskAssessment {
	factors := []Phase6RiskFactor{}
	add := func(name string, value, weight float64, reason string) {
		score := Clamp(value, 0, 1) * weight
		factors = append(factors, Phase6RiskFactor{Name: name, Value: value, Weight: weight, Score: score, Reason: reason})
	}
	add("cpu_utilization", cpuUtil, 0.35, "current CPU utilization")
	add("memory_utilization", memUtil, 0.35, "current memory utilization")
	add("forecast_cpu", forecastCPU, 0.30, "forecasted CPU utilization")
	var total float64
	for _, f := range factors {
		total += f.Score
	}
	return Phase6RiskAssessment{Total: Clamp(total, 0, 1), Factors: factors, Note: "heuristic score; not a calibrated failure probability"}
}

// ExplainRisk returns a human-readable explanation.
func ExplainRisk(r Phase6RiskAssessment) string {
	return fmt.Sprintf("risk=%.2f (heuristic): %d factors", r.Total, len(r.Factors))
}
