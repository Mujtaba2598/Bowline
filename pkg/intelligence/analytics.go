// Package intelligence contains Bowline's deterministic analytics: time-series
// forecasting, anomaly detection, fragmentation analysis, deployment risk
// scoring and failure diagnosis. It uses no external AI service and every
// result is derived from observed cluster data.
package intelligence

import (
	"math"
	"sort"
	"time"
)

// Trend is the result of a least-squares linear fit over equally spaced
// samples (x = 0..n-1).
type Trend struct {
	Slope     float64 `json:"slope"`
	Intercept float64 `json:"intercept"`
	R2        float64 `json:"r2"`
	N         int     `json:"n"`
}

// LinearTrend fits y = slope*x + intercept to equally spaced samples.
func LinearTrend(values []float64) Trend {
	n := len(values)
	if n == 0 {
		return Trend{}
	}
	if n == 1 {
		return Trend{Intercept: values[0], N: 1}
	}
	var sumX, sumY float64
	for i, v := range values {
		sumX += float64(i)
		sumY += v
	}
	mx := sumX / float64(n)
	my := sumY / float64(n)
	var num, den float64
	for i, v := range values {
		dx := float64(i) - mx
		num += dx * (v - my)
		den += dx * dx
	}
	var slope, intercept float64
	if den != 0 {
		slope = num / den
	}
	intercept = my - slope*mx
	var ssTot, ssRes float64
	for i, v := range values {
		pred := intercept + slope*float64(i)
		ssTot += (v - my) * (v - my)
		ssRes += (v - pred) * (v - pred)
	}
	r2 := 1.0
	if ssTot > 0 {
		r2 = 1 - ssRes/ssTot
		if r2 < 0 {
			r2 = 0
		}
		if r2 > 1 {
			r2 = 1
		}
	} else {
		r2 = 1 // constant series fits perfectly
	}
	return Trend{Slope: slope, Intercept: intercept, R2: r2, N: n}
}

// PredictAt returns the fitted value at sample index x.
func (t Trend) PredictAt(x int) float64 {
	return t.Intercept + t.Slope*float64(x)
}

// PredictNext returns predictions for the next steps samples beyond the
// fitted series.
func (t Trend) PredictNext(steps int) []float64 {
	out := make([]float64, 0, steps)
	for i := 0; i < steps; i++ {
		out = append(out, t.PredictAt(t.N+i))
	}
	return out
}

// Mean returns the arithmetic mean.
func Mean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	var s float64
	for _, v := range values {
		s += v
	}
	return s / float64(len(values))
}

// SortedCopy returns an ascending copy of values.
func SortedCopy(values []float64) []float64 {
	out := append([]float64(nil), values...)
	sort.Float64s(out)
	return out
}

// Median returns the median of values.
func Median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	s := SortedCopy(values)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// Percentile returns the p-th percentile (0..1) with linear interpolation.
func Percentile(values []float64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	if p <= 0 {
		return SortedCopy(values)[0]
	}
	if p >= 1 {
		return SortedCopy(values)[len(values)-1]
	}
	s := SortedCopy(values)
	idx := p * float64(len(s)-1)
	lo := int(math.Floor(idx))
	hi := int(math.Ceil(idx))
	if lo == hi {
		return s[lo]
	}
	frac := idx - float64(lo)
	return s[lo]*(1-frac) + s[hi]*frac
}

// MAD returns the median absolute deviation from the median.
func MAD(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	med := Median(values)
	dev := make([]float64, len(values))
	for i, v := range values {
		dev[i] = math.Abs(v - med)
	}
	return Median(dev)
}

// RobustZ returns a robust z-score for the latest value relative to history.
// It uses the median and the median absolute deviation. When the MAD is zero
// it falls back to the mean absolute deviation, and then to zero.
func RobustZ(history []float64, latest float64) float64 {
	if len(history) < 3 {
		return 0
	}
	med := Median(history)
	sigma := 1.4826 * MAD(history)
	if sigma == 0 {
		var sum float64
		for _, v := range history {
			sum += math.Abs(v - med)
		}
		sigma = sum / float64(len(history))
	}
	if sigma == 0 {
		if latest == med {
			return 0
		}
		// Constant history and a different latest value is infinitely
		// surprising; report a large bounded z-score.
		return 10
	}
	return (latest - med) / sigma
}

// EWMA returns the exponentially weighted moving average of values with
// smoothing factor alpha (0 < alpha <= 1). The result is the smoothed value at
// the latest sample.
func EWMA(values []float64, alpha float64) float64 {
	if len(values) == 0 {
		return 0
	}
	if alpha <= 0 || alpha > 1 {
		alpha = 0.3
	}
	avg := values[0]
	for _, v := range values[1:] {
		avg = alpha*v + (1-alpha)*avg
	}
	return avg
}

// ConfidenceFromTrend maps trend strength and sample count to a 0..1
// confidence value for a forecast.
func ConfidenceFromTrend(t Trend) float64 {
	if t.N < 3 {
		return 0.1
	}
	sampleFactor := math.Min(1, float64(t.N)/12.0)
	fit := math.Max(0, t.R2)
	c := (0.35 + 0.65*fit) * (0.4 + 0.6*sampleFactor)
	if c > 0.95 {
		c = 0.95
	}
	return math.Round(c*100) / 100
}

// SecondsToThreshold estimates how long until a linearly trending series
// reaches threshold. It returns ok=false when the series is already above the
// threshold (eta is then zero and ok is true) or when the trend is flat or
// falling, or when there are fewer than 4 samples, or the fit is weak
// (R² < 0.3). A weak fit means the estimate is not useful.
func SecondsToThreshold(values []float64, interval time.Duration, threshold float64) (time.Duration, bool) {
	tr := LinearTrend(values)
	if tr.N < 4 || tr.R2 < 0.3 {
		return 0, false
	}
	last := tr.PredictAt(tr.N - 1)
	if last >= threshold {
		return 0, true
	}
	if tr.Slope <= 0 {
		return 0, false
	}
	steps := (threshold - last) / tr.Slope
	if steps < 0 || math.IsNaN(steps) || math.IsInf(steps, 0) {
		return 0, false
	}
	eta := time.Duration(steps * float64(interval))
	if eta < 0 || eta > 30*24*time.Hour {
		return 0, false
	}
	return eta, true
}

// Clamp bounds v to [lo, hi].
func Clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Round1 rounds to one decimal place.
func Round1(v float64) float64 {
	return math.Round(v*10) / 10
}
