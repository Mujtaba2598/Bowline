# Phase 6 — Operations Guide

## Usage

- Forecasting: choose method based on data characteristics; compare against
  persistence baseline.
- Anomaly detection: tune threshold; robust method reduces false positives
  on noisy data.
- Risk: treat as heuristic; investigate high scores, do not auto-act.
- Capacity: review recommendations manually; never auto-provision.
- Scheduling recommendations: advisory only; existing scheduler validates.

## Safety

- Insufficient data returns explicit reason/uncertainty.
- Invalid inputs should be validated by callers.
- No automatic infrastructure changes.