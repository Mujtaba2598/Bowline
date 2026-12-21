package securitypolicy

import "testing"

func TestInvalidPolicyFailClosed(t *testing.T) {
	p := Policy{Name: "", RequiredIsolation: "bogus"}
	vr := Validate(p)
	if vr.Valid {
		t.Fatal("expected invalid")
	}
	d := Evaluate(p, "process", 1, 1, false)
	if d.Allowed {
		t.Fatal("invalid policy must not allow")
	}
}

func TestEvaluateDeniesPrivileged(t *testing.T) {
	p := Policy{Name: "p", AllowPrivileged: false}
	d := Evaluate(p, "process", 1, 1, true)
	if d.Allowed {
		t.Fatal("expected deny")
	}
}

func TestEvaluateAllowsValid(t *testing.T) {
	p := Policy{Name: "p", AllowedRuntimes: []string{"process"}, MaxCPU: 2000}
	d := Evaluate(p, "process", 1000, 1, false)
	if !d.Allowed {
		t.Fatalf("expected allow: %s", d.Reason)
	}
}
