package rbac

import (
	"sync"
	"testing"
)

func TestDenyByDefault(t *testing.T) {
	e := NewEngine()
	d := e.Authorize("nobody", "workload", "read", "default")
	if d.Allowed {
		t.Fatal("expected deny")
	}
}

func TestViewerAllowed(t *testing.T) {
	e := NewEngine()
	_ = e.AddBinding(Binding{Subject: "v", Role: "viewer", Scope: "default"})
	d := e.Authorize("v", "workload", "read", "default")
	if !d.Allowed {
		t.Fatal("expected allow")
	}
	d2 := e.Authorize("v", "workload", "write", "default")
	if d2.Allowed {
		t.Fatal("expected deny")
	}
}

func TestScopeViolation(t *testing.T) {
	e := NewEngine()
	_ = e.AddBinding(Binding{Subject: "v", Role: "viewer", Scope: "ns1"})
	d := e.Authorize("v", "workload", "read", "ns2")
	if d.Allowed {
		t.Fatal("expected deny")
	}
}

func TestUnknownRoleRejected(t *testing.T) {
	e := NewEngine()
	err := e.AddBinding(Binding{Subject: "x", Role: "ghost", Scope: "default"})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestWildcardRejectedForNonAdmin(t *testing.T) {
	e := NewEngine()
	// inject a role with wildcard via admin? Use AddRole then binding
	_ = e.AddRole(Role{Name: "bad", Permissions: []Permission{{Resource: "*", Action: "*"}}})
	_ = e.AddBinding(Binding{Subject: "u", Role: "bad", Scope: "default"})
	d := e.Authorize("u", "workload", "read", "default")
	if d.Allowed {
		t.Fatal("wildcard should not be allowed for non-admin")
	}
}

func TestConcurrentAuth(t *testing.T) {
	e := NewEngine()
	_ = e.AddBinding(Binding{Subject: "v", Role: "viewer", Scope: "default"})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.Authorize("v", "workload", "read", "default")
		}()
	}
	wg.Wait()
}
