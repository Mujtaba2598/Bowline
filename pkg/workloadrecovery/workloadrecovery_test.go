package workloadrecovery

import "testing"

func TestStatefulNoReschedule(t *testing.T) {
	s := State{Desired: "1", Actual: "Failed", Observed: "NotReady", Stateful: true}
	a, _ := Decide(s, Policy{MaxRestarts: 2, Restarts: 0})
	if a != ActionRestart {
		t.Fatalf("got %s", a)
	}
	s2 := State{Desired: "1", Actual: "Failed", Observed: "NotReady", Stateful: true}
	a2, _ := Decide(s2, Policy{MaxRestarts: 0, Restarts: 0})
	if a2 != ActionManual {
		t.Fatalf("got %s", a2)
	}
	// node unreachable stateful -> wait
	s3 := State{Desired: "1", Actual: "", Observed: "NotReady", Stateful: true}
	a3, _ := Decide(s3, Policy{})
	if a3 != ActionWait {
		t.Fatalf("got %s", a3)
	}
	if err := Validate(s3, ActionReschedule); err == nil {
		t.Fatal("expected validation error")
	}
}

func TestStatelessReschedule(t *testing.T) {
	s := State{Desired: "1", Actual: "", Observed: "NotReady", Stateful: false}
	a, _ := Decide(s, Policy{})
	if a != ActionReschedule {
		t.Fatalf("got %s", a)
	}
}
