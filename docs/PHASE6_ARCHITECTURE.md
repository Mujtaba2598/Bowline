# Phase 6 — Intelligence Architecture

## New capabilities (additive)

- Forecasting: moving average, exponential smoothing, Holt linear trend,
  regression, persistence baseline, seasonal naive.
- Anomaly detection: robust median/MAD z-score, EWMA deviation.
- Risk scoring: explainable weighted factors; explicitly heuristic, not
  calibrated probability.
- Capacity planning: headroom and evidence-based recommendations.
- Predictive scheduling: non-executing placement recommendation wrapper.
- Synthetic datasets: stable, growth, spike, seasonal, noisy.

## Evaluation

Existing `pkg/eval` provides MAE, RMSE, anomaly confusion metrics,
calibration error. Forecast methods compared against persistence baseline.

## Safety

Intelligence never executes infrastructure changes. Recommendations are
separate from scheduling execution. Low confidence and invalid inputs
return explicit uncertainty or errors.