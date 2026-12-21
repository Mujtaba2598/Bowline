package secretstore

import (
	"fmt"
	"strings"
	"testing"
)

func TestSecretValueRedacted(t *testing.T) {
	sv := NewSecretValue("supersecret")
	if strings.Contains(fmt.Sprintf("%v", sv), "supersecret") {
		t.Fatal("leaked in format")
	}
	if sv.String() != "[REDACTED]" {
		t.Fatal("string not redacted")
	}
	if strings.Contains(fmt.Sprintf("%#v", sv), "supersecret") {
		t.Fatal("leaked in GoString")
	}
}

func TestMemoryBackendRoundTrip(t *testing.T) {
	b := NewMemoryBackend()
	ref := SecretRef{Namespace: "default", Name: "db"}
	if err := b.Put(ref, map[string]string{"password": "p"}); err != nil {
		t.Fatal(err)
	}
	got, err := b.Get(ref)
	if err != nil || got["password"].Value() != "p" {
		t.Fatal("round trip failed")
	}
}

func TestRedact(t *testing.T) {
	out := Redact("password=pw", []string{"pw"})
	if out != "password=[REDACTED]" {
		t.Fatalf("got %s", out)
	}
}
