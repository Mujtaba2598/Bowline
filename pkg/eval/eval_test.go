package eval

import (
	"math"
	"testing"

	"github.com/Mujtaba2598/Bowline/pkg/intelligence"
)

func TestForecastErrorPerfect(t *testing.T) {
	fe := EvaluateForecast([]float64{1, 2, 3}, []float64{1, 2, 3})
	if fe.MAE != 0 || fe.RMSE != 0 || fe.N != 3 {
		t.Fatalf("got %+v", fe)
	}
}

func TestAnomalyMetrics(t *testing.T) {
	pred := []bool{true, false, true, false}
	act := []bool{true, false, false, true}
	m := EvaluateAnomalies(pred, act)
	if m.TP != 1 || m.FP != 1 || m.FN != 1 || m.TN != 1 {
		t.Fatalf("got %+v", m)
	}
	if m.Precision != 0.5 || m.Recall != 0.5 || m.FPR != 0.5 {
		t.Fatalf("rates: %+v", m)
	}
}

func TestCalibrationError(t *testing.T) {
	ce := CalibrationError([]float64{0.9, 0.1}, []bool{true, false})
	if math.Abs(ce-0.1) > 1e-9 {
		t.Fatalf("got %v", ce)
	}
}

func TestIntelligenceForecastEvaluation(t *testing.T) {
	// Deterministic linear series; forecast next value.
	values := []float64{10, 20, 30, 40, 50}
	tr := intelligence.LinearTrend(values)
	pred := tr.PredictNext(1)
	actual := []float64{60}
	fe := EvaluateForecast(actual, pred)
	if fe.MAE != 0 {
		t.Fatalf("forecast MAE should be 0, got %v", fe.MAE)
	}
}
