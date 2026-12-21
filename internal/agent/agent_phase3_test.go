package agent

import (
	"testing"
)

func TestAgentNewValidationPhase3(t *testing.T) {
	if _, err := New(Config{Server: "http://x", Name: ""}); err == nil {
		t.Fatal("expected error for missing name")
	}
	if _, err := New(Config{Server: "", Name: "n"}); err == nil {
		t.Fatal("expected error for missing server")
	}
	if _, err := New(Config{Server: "http://x", Name: "n", Runtimes: []string{"bogus"}}); err == nil {
		t.Fatal("expected error for unknown runtime")
	}
	a, err := New(Config{Server: "http://x", Name: "n"})
	if err != nil {
		t.Fatal(err)
	}
	if a.NodeName() != "n" {
		t.Fatalf("node name mismatch")
	}
}
