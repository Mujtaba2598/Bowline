package securitysdk

import (
	"testing"

	"github.com/Mujtaba2598/Bowline/pkg/securitypolicy"
)

func TestSDKAuthorize(t *testing.T) {
	s := New()
	d := s.Authorize("nobody", "workload", "read", "default")
	if d.Allowed {
		t.Fatal("expected deny")
	}
}

func TestSDKEvaluatePolicy(t *testing.T) {
	s := New()
	p := securitypolicy.Policy{Name: "p"}
	d := s.EvaluatePolicy(p, "process", 1, 1, false)
	if !d.Allowed {
		t.Fatalf("expected allow: %s", d.Reason)
	}
}
