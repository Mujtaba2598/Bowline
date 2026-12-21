package sdk

import (
	"errors"
	"testing"
)

func TestNewValidation(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("expected error for empty server")
	}
	if _, err := New(Config{Server: "ftp://example.com"}); err == nil {
		t.Fatal("expected error for bad scheme")
	}
	c, err := New(Config{Server: "http://localhost:8080", Token: "tok"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Token() != "tok" {
		t.Fatal("token not stored")
	}
	c.SetToken("new")
	if c.Token() != "new" {
		t.Fatal("SetToken failed")
	}
}

func TestDecodeAPIError(t *testing.T) {
	err := decodeAPIError(404, []byte(`{"error":{"code":"NotFound","message":"missing"}}`))
	var ae *APIError
	if !errors.As(err, &ae) {
		t.Fatal("expected APIError")
	}
	if ae.Code != "NotFound" || ae.StatusCode != 404 {
		t.Fatalf("got %+v", ae)
	}
	// fallback to status text when body empty
	err2 := decodeAPIError(500, []byte(""))
	ae2 := err2.(*APIError)
	if ae2.Message != "Internal Server Error" {
		t.Fatalf("got %q", ae2.Message)
	}
}
