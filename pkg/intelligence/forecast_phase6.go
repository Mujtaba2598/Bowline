package intelligence

import "math"

// ForecastResult holds a forecast and its metadata.
type ForecastResult struct {
	Method     string
	Values     []float64
	Confidence float64
	Reason     string
}

// MovingAverageForecast computes a simple moving average and projects it.
func MovingAverageForecast(values []float64, window, horizon int) ForecastResult {
	if len(values) == 0 || horizon <= 0 {
		return ForecastResult{Method: "moving_average", Reason: "insufficient data"}
	}
	if window <= 0 || window > len(values) {
		window = len(values)
	}
	var s float64
	for i := len(values) - window; i < len(values); i++ {
		s += values[i]
	}
	avg := s / float64(window)
	out := make([]float64, horizon)
	for i := range out {
		out[i] = avg
	}
	conf := ConfidenceFromTrend(LinearTrend(values))
	return ForecastResult{Method: "moving_average", Values: out, Confidence: conf}
}

// ExponentialSmoothingForecast applies single exponential smoothing.
func ExponentialSmoothingForecast(values []float64, alpha float64, horizon int) ForecastResult {
	if len(values) == 0 || horizon <= 0 {
		return ForecastResult{Method: "exponential_smoothing", Reason: "insufficient data"}
	}
	if alpha <= 0 || alpha > 1 {
		alpha = 0.3
	}
	level := values[0]
	for _, v := range values[1:] {
		level = alpha*v + (1-alpha)*level
	}
	out := make([]float64, horizon)
	for i := range out {
		out[i] = level
	}
	return ForecastResult{Method: "exponential_smoothing", Values: out, Confidence: ConfidenceFromTrend(LinearTrend(values))}
}

// HoltForecast uses Holt's linear trend (reuses LinearTrend).
func HoltForecast(values []float64, horizon int) ForecastResult {
	if len(values) < 2 || horizon <= 0 {
		return ForecastResult{Method: "holt", Reason: "insufficient data"}
	}
	tr := LinearTrend(values)
	out := tr.PredictNext(horizon)
	return ForecastResult{Method: "holt", Values: out, Confidence: ConfidenceFromTrend(tr)}
}

// RegressionForecast fits a linear trend and projects it (alias for Holt).
func RegressionForecast(values []float64, horizon int) ForecastResult {
	r := HoltForecast(values, horizon)
	r.Method = "regression"
	return r
}

// BaselinePersistenceForecast repeats the last value.
func BaselinePersistenceForecast(values []float64, horizon int) ForecastResult {
	if len(values) == 0 || horizon <= 0 {
		return ForecastResult{Method: "persistence", Reason: "insufficient data"}
	}
	last := values[len(values)-1]
	out := make([]float64, horizon)
	for i := range out {
		out[i] = last
	}
	return ForecastResult{Method: "persistence", Values: out, Confidence: 0.5}
}

// SeasonalNaiveForecast repeats the last season if enough data.
func SeasonalNaiveForecast(values []float64, season, horizon int) ForecastResult {
	if len(values) < season || season <= 0 || horizon <= 0 {
		return BaselinePersistenceForecast(values, horizon)
	}
	out := make([]float64, horizon)
	for i := 0; i < horizon; i++ {
		out[i] = values[len(values)-season+i%season]
	}
	return ForecastResult{Method: "seasonal_naive", Values: out, Confidence: ConfidenceFromTrend(LinearTrend(values))}
}

// ClampForecast non-negativity.
func ClampForecast(v []float64) []float64 {
	out := make([]float64, len(v))
	for i, x := range v {
		if x < 0 {
			out[i] = 0
		} else {
			out[i] = x
		}
	}
	_ = math.Abs
	return out
}
