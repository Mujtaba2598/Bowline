// Package eval provides deterministic evaluation helpers for Bowline's
// intelligence heuristics. It reports metrics; it does not claim accuracy.
package eval

import "math"

// ForecastError computes mean absolute error and RMSE between actual and
// predicted series (equal length).
type ForecastError struct {
	MAE  float64
	RMSE float64
	N    int
}

func EvaluateForecast(actual, predicted []float64) ForecastError {
	n := len(actual)
	if len(predicted) < n {
		n = len(predicted)
	}
	if n == 0 {
		return ForecastError{}
	}
	var ae, se float64
	for i := 0; i < n; i++ {
		d := actual[i] - predicted[i]
		ae += math.Abs(d)
		se += d * d
	}
	return ForecastError{MAE: ae / float64(n), RMSE: math.Sqrt(se / float64(n)), N: n}
}

// AnomalyMetrics holds confusion-matrix counts and derived rates.
type AnomalyMetrics struct {
	TP        int
	FP        int
	FN        int
	TN        int
	Precision float64
	Recall    float64
	FPR       float64
}

func EvaluateAnomalies(predicted, actual []bool) AnomalyMetrics {
	m := AnomalyMetrics{}
	n := len(predicted)
	if len(actual) < n {
		n = len(actual)
	}
	for i := 0; i < n; i++ {
		switch {
		case predicted[i] && actual[i]:
			m.TP++
		case predicted[i] && !actual[i]:
			m.FP++
		case !predicted[i] && actual[i]:
			m.FN++
		default:
			m.TN++
		}
	}
	if m.TP+m.FP > 0 {
		m.Precision = float64(m.TP) / float64(m.TP+m.FP)
	}
	if m.TP+m.FN > 0 {
		m.Recall = float64(m.TP) / float64(m.TP+m.FN)
	}
	if m.FP+m.TN > 0 {
		m.FPR = float64(m.FP) / float64(m.FP+m.TN)
	}
	return m
}

// CalibrationError returns mean absolute difference between predicted
// confidence and observed outcome frequency (binned not; simple mean).
func CalibrationError(confidences []float64, outcomes []bool) float64 {
	n := len(confidences)
	if len(outcomes) < n {
		n = len(outcomes)
	}
	if n == 0 {
		return 0
	}
	var s float64
	for i := 0; i < n; i++ {
		o := 0.0
		if outcomes[i] {
			o = 1.0
		}
		s += math.Abs(confidences[i] - o)
	}
	return s / float64(n)
}

// CapacityError is alias for forecast error on capacity predictions.
func CapacityError(actual, predicted []float64) ForecastError {
	return EvaluateForecast(actual, predicted)
}
