package intelligence

import "math"

// AnomalyResult describes a detected anomaly.
type AnomalyResult struct {
	Score     float64
	Severity  string
	IsAnomaly bool
	Baseline  float64
	Reason    string
}

// RobustAnomaly detects anomalies using median and MAD (robust z).
func RobustAnomaly(history []float64, value float64, threshold float64) AnomalyResult {
	z := RobustZ(history, value)
	res := AnomalyResult{Score: z, Baseline: Median(history)}
	if threshold <= 0 {
		threshold = 3.5
	}
	if math.Abs(z) >= threshold {
		res.IsAnomaly = true
		if math.Abs(z) >= threshold*2 {
			res.Severity = "critical"
		} else {
			res.Severity = "warning"
		}
	} else {
		res.Severity = "none"
	}
	res.Reason = "robust z-score vs historical median/MAD"
	return res
}

// EWMADeviation detects deviation from an EWMA baseline.
func EWMADeviation(history []float64, value float64, alpha, threshold float64) AnomalyResult {
	if alpha <= 0 || alpha > 1 {
		alpha = 0.3
	}
	baseline := EWMA(history, alpha)
	resid := value - baseline
	// estimate std from history residuals
	var se float64
	lvl := history[0]
	for _, v := range history {
		lvl = alpha*v + (1-alpha)*lvl
	}
	for _, v := range history {
		d := v - lvl
		se += d * d
	}
	sd := 1.0
	if len(history) > 1 {
		sd = math.Sqrt(se / float64(len(history)))
	}
	if sd == 0 {
		sd = 1
	}
	z := resid / sd
	res := AnomalyResult{Score: z, Baseline: baseline, Reason: "EWMA deviation"}
	if math.Abs(z) >= threshold && threshold > 0 {
		res.IsAnomaly = true
		res.Severity = "warning"
	} else {
		res.Severity = "none"
	}
	return res
}
