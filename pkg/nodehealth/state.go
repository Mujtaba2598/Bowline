// Package nodehealth models node health transitions.
package nodehealth

import "fmt"

// State is a node health state.
type State string

const (
	StateReady       State = "Ready"
	StateNotReady    State = "NotReady"
	StateUnknown     State = "Unknown"
	StateDraining    State = "Draining"
	StateTerminating State = "Terminating"
)

// Event drives transitions.
type Event string

const (
	EventHeartbeatReceived  Event = "HeartbeatReceived"
	EventHeartbeatExpired   Event = "HeartbeatExpired"
	EventDrainRequested     Event = "DrainRequested"
	EventTerminateRequested Event = "TerminateRequested"
	EventRecovered          Event = "Recovered"
)

// transitionTable defines allowed transitions.
var transitionTable = map[State]map[Event]State{
	StateUnknown:     {EventHeartbeatReceived: StateReady, EventTerminateRequested: StateTerminating},
	StateReady:       {EventHeartbeatExpired: StateNotReady, EventDrainRequested: StateDraining, EventTerminateRequested: StateTerminating},
	StateNotReady:    {EventHeartbeatReceived: StateReady, EventTerminateRequested: StateTerminating},
	StateDraining:    {EventHeartbeatExpired: StateNotReady, EventTerminateRequested: StateTerminating, EventRecovered: StateReady},
	StateTerminating: {},
}

// Transition returns the new state or an error if not allowed.
func Transition(current State, ev Event) (State, error) {
	next, ok := transitionTable[current][ev]
	if !ok {
		return current, fmt.Errorf("invalid transition %s --%s", current, ev)
	}
	return next, nil
}

// IsSchedulable reports whether workloads can be placed on the node.
func IsSchedulable(s State) bool {
	return s == StateReady
}
