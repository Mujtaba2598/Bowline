package securityaudit

import (
	"testing"
)

func TestEventCreation(t *testing.T) {
	e := NewEvent(CategoryAuth, "alice", "login", "auth", "default", "success", "ok")
	if e.Actor != "alice" {
		t.Fatal("actor")
	}
	if e.Outcome != "success" {
		t.Fatal("outcome")
	}
	if e.Reason == "leaked_secret" {
		t.Fatal("bad reason")
	}
}

func TestInMemoryWriter(t *testing.T) {
	w := NewInMemoryWriter()
	e1 := NewEvent(CategoryAuth, "a", "act", "res", "scope", "out", "reason")
	e2 := NewEvent(CategoryPolicy, "b", "act2", "res2", "scope2", "out2", "reason2")
	_ = w.Write(&e1)
	_ = w.Write(&e2)
	evts := w.Events()
	if len(evts) != 2 {
		t.Fatalf("expected 2, got %d", len(evts))
	}
}

func TestRedactor(t *testing.T) {
	r := &Redactor{}
	m := map[string]any{"token": "s3cr3t", "count": 5, "host": "localhost"}
	redacted := r.RedactMetadata(m)
	if redacted["token"] != "[REDACTED]" {
		t.Fatal("token not redacted")
	}
	if redacted["count"] != 5 {
		t.Fatal("count changed")
	}
	if redacted["host"] != "[REDACTED]" {
		t.Fatal("host not redacted")
	}
}

func TestEnsureEvent(t *testing.T) {
	if EnsureEvent(nil) {
		t.Fatal("expected false")
	}
	e := NewEvent(CategoryFail, "", "act", "res", "scope", "out", "reason")
	if EnsureEvent(&e) {
		t.Fatal("expected false for empty actor")
	}
}
