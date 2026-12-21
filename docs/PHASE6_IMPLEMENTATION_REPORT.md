# Phase 6 — Implementation Report

## New files

- `pkg/intelligence/forecast_phase6.go`
- `pkg/intelligence/anomaly_phase6.go`
- `pkg/intelligence/risk_phase6.go`
- `pkg/intelligence/capacity_phase6.go`
- `pkg/intelligence/schedrec_phase6.go`
- `pkg/intelligence/datasets_phase6.go`
- `pkg/intelligence/phase6_test.go`

## Algorithms

- Moving average, exponential smoothing, Holt linear trend, regression,
  persistence baseline, seasonal naive.
- Robust anomaly via median/MAD.
- EWMA deviation.
- Weighted risk factors with documented weights.
- Capacity headroom thresholds.

## Limitations

- No seasonal Holt-Winters implementation (only seasonal naive).
- Risk scores are heuristic, not calibrated probabilities.
- Predictive scheduling wraps existing scheduler; no new optimizer.