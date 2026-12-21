// Package workloadrecovery models safe workload recovery decisions.
package workloadrecovery

import "fmt"

// State captures the four state views.
type State struct {
	Desired   string
	Observed  string
	Allocated string
	Actual    string
	Stateful  bool
}

// Action is a recovery action.
type Action string

const (
	ActionNone       Action = "none"
	ActionRestart    Action = "restart"
	ActionReschedule Action = "reschedule"
	ActionWait       Action = "wait"
	ActionManual     Action = "manual"
)

// Policy controls recovery.
type Policy struct {
	MaxRestarts int
	Restarts    int
}

// Decide returns the recovery action. Stateful workloads are never
// auto-rescheduled.
func Decide(s State, p Policy) (Action, string) {
	if s.Actual == "Running" {
		return ActionNone, "already running"
	}
	if s.Desired == "0" || s.Desired == "" {
		return ActionNone, "desired replicas zero"
	}
	if s.Stateful {
		if s.Actual == "Failed" {
			if p.Restarts < p.MaxRestarts {
				return ActionRestart, "stateful workload restart in place"
			}
			return ActionManual, "restart limit reached for stateful workload"
		}
		// node unreachable: wait, do not reschedule
		if s.Observed == "NotReady" || s.Observed == "Unknown" {
			return ActionWait, "stateful workload waits for node recovery"
		}
	}
	if s.Actual == "Failed" {
		if p.Restarts < p.MaxRestarts {
			return ActionRestart, "restart failed allocation"
		}
		return ActionReschedule, "restart limit reached; reschedule"
	}
	if s.Observed == "NotReady" || s.Observed == "Unknown" {
		return ActionReschedule, "node not ready; reschedule stateless workload"
	}
	return ActionWait, "insufficient information"
}

// Validate ensures the decision is safe for stateful workloads.
func Validate(s State, a Action) error {
	if s.Stateful && a == ActionReschedule {
		return fmt.Errorf("rescheduling stateful workload is not allowed")
	}
	return nil
}
