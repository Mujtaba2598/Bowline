package nodehealth

import "testing"

func TestTransitions(t *testing.T) {
	s, err := Transition(StateUnknown, EventHeartbeatReceived)
	if err != nil || s != StateReady {
		t.Fatalf("got %s %v", s, err)
	}
	s, err = Transition(StateReady, EventHeartbeatExpired)
	if err != nil || s != StateNotReady {
		t.Fatalf("got %s %v", s, err)
	}
	// invalid
	if _, err := Transition(StateTerminating, EventHeartbeatReceived); err == nil {
		t.Fatal("expected error")
	}
}

func TestIsSchedulable(t *testing.T) {
	if !IsSchedulable(StateReady) {
		t.Fatal("ready should be schedulable")
	}
	if IsSchedulable(StateNotReady) {
		t.Fatal("notready should not be schedulable")
	}
}
