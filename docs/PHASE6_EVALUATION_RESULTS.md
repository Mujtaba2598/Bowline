# Phase 6 — Evaluation Results

## Forecasting

Forecasting methods are evaluated using `pkg/eval.EvaluateForecast` (MAE,
RMSE). Deterministic datasets in `pkg/intelligence` provide reproducible
inputs. Baseline persistence forecast is included for comparison.

## Anomaly detection

`pkg/eval.EvaluateAnomalies` provides precision, recall, FPR. Robust
anomaly tested on stable and spike datasets.

## Risk

Risk scores are heuristic; no calibration study performed. Do not treat as
failure probability.

## Capacity

Capacity plan tested with threshold scenarios.

## Skipped

No real production data available; all datasets synthetic.