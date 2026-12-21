package intelligence

import "math"

// Dataset is a named time series.
type Dataset struct {
	Name   string
	Values []float64
}

// StableDataset returns a flat series.
func StableDataset(n int) Dataset {
	v := make([]float64, n)
	for i := range v {
		v[i] = 50
	}
	return Dataset{Name: "stable", Values: v}
}

// GrowthDataset returns a gradually increasing series.
func GrowthDataset(n int) Dataset {
	v := make([]float64, n)
	for i := range v {
		v[i] = 10 + float64(i)*0.5
	}
	return Dataset{Name: "growth", Values: v}
}

// SpikeDataset returns a stable series with one spike.
func SpikeDataset(n int) Dataset {
	v := make([]float64, n)
	for i := range v {
		v[i] = 20
	}
	if n > 5 {
		v[n/2] = 95
	}
	return Dataset{Name: "spike", Values: v}
}

// SeasonalDataset returns a seasonal series.
func SeasonalDataset(n, period int) Dataset {
	v := make([]float64, n)
	for i := range v {
		v[i] = 50 + 20*math.Sin(2*math.Pi*float64(i)/float64(period))
	}
	return Dataset{Name: "seasonal", Values: v}
}

// NoisyDataset returns a noisy series.
func NoisyDataset(n int, seed float64) Dataset {
	v := make([]float64, n)
	for i := range v {
		v[i] = 50 + (math.Sin(float64(i)*1.3+seed) * 5)
	}
	return Dataset{Name: "noisy", Values: v}
}
