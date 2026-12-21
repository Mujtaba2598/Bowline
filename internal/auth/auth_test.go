package auth

import (
	"testing"
	"time"
)

func TestPasswordHashing(t *testing.T) {
	hash, err := HashPassword("correct-horse")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if hash == "correct-horse" || !VerifyPassword(hash, "correct-horse") {
		t.Fatalf("valid password rejected")
	}
	if VerifyPassword(hash, "wrong-horse") {
		t.Fatalf("invalid password accepted")
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatalf("short password accepted")
	}
}

func TestTokens(t *testing.T) {
	tm := NewTokenManager([]byte("test-secret"), time.Hour)
	now := time.Now()
	tok, exp, err := tm.Issue("admin", "uid-1", "user", now)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if !exp.After(now) {
		t.Fatalf("expiry not in the future")
	}
	claims, err := tm.Parse(tok)
	if err != nil || claims.Subject != "admin" || claims.Type != "user" {
		t.Fatalf("parse: %+v err=%v", claims, err)
	}
	// Tampered token must be rejected.
	bad := tok[:len(tok)-2] + "xx"
	if _, err := tm.Parse(bad); err == nil {
		t.Fatalf("tampered token accepted")
	}
	// Token signed with another key must be rejected.
	other := NewTokenManager([]byte("other-secret"), time.Hour)
	if _, err := other.Parse(tok); err == nil {
		t.Fatalf("token verified with wrong key")
	}
	// Expired token must be rejected.
	expired, _, err := tm.Issue("admin", "uid-1", "user", now.Add(-2*time.Hour))
	if err != nil {
		t.Fatalf("issue expired: %v", err)
	}
	if _, err := tm.Parse(expired); err == nil {
		t.Fatalf("expired token accepted")
	}
}

func TestSecretBox(t *testing.T) {
	key, err := GenerateEncryptionKey()
	if err != nil {
		t.Fatalf("key: %v", err)
	}
	box, err := NewSecretBox(key)
	if err != nil {
		t.Fatalf("box: %v", err)
	}
	data := map[string]string{"password": "s3cret", "token": "abc"}
	enc, err := box.Encrypt(data)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if enc == "" || enc == "s3cret" {
		t.Fatalf("ciphertext looks wrong: %q", enc)
	}
	dec, err := box.Decrypt(enc)
	if err != nil || dec["password"] != "s3cret" || dec["token"] != "abc" {
		t.Fatalf("decrypt: %+v err=%v", dec, err)
	}
	// Nonce must differ between encryptions.
	enc2, _ := box.Encrypt(data)
	if enc == enc2 {
		t.Fatalf("encryption is not randomized")
	}
	// Wrong key must fail.
	key2, _ := GenerateEncryptionKey()
	box2, _ := NewSecretBox(key2)
	if _, err := box2.Decrypt(enc); err == nil {
		t.Fatalf("decryption with wrong key succeeded")
	}
	if _, err := NewSecretBox([]byte("short")); err == nil {
		t.Fatalf("short key accepted")
	}
}

func TestAllowed(t *testing.T) {
	rules := []PolicyRule{
		{Resources: []string{"workloads", "nodes"}, Verbs: []string{"get", "list"}},
		{Resources: []string{"events"}, Verbs: []string{"*"}},
	}
	cases := []struct {
		res, verb string
		want      bool
	}{
		{"workloads", "get", true},
		{"workloads", "delete", false},
		{"nodes", "list", true},
		{"events", "watch", true},
		{"secrets", "get", false},
	}
	for _, c := range cases {
		if got := Allowed(rules, c.res, c.verb); got != c.want {
			t.Errorf("Allowed(%s,%s)=%v want %v", c.res, c.verb, got, c.want)
		}
	}
	if !Allowed([]PolicyRule{{Resources: []string{"*"}, Verbs: []string{"*"}}}, "anything", "delete") {
		t.Errorf("wildcard rule did not allow")
	}
	if Allowed(nil, "workloads", "get") {
		t.Errorf("empty rules must deny")
	}
}
