package sdk

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVersionAndListNodesMock(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/version" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"version": "0.1.0"})
			return
		}
		if r.URL.Path == "/api/v1/nodes" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{}})
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer ts.Close()
	c, err := New(Config{Server: ts.URL})
	if err != nil {
		t.Fatal(err)
	}
	v, err := c.Version(context.Background())
	if err != nil || v["version"] != "0.1.0" {
		t.Fatalf("version: %v %v", v, err)
	}
	nodes, err := c.ListNodes(context.Background())
	if err != nil {
		t.Fatalf("list nodes: %v", err)
	}
	if len(nodes) != 0 {
		t.Fatalf("expected 0 nodes, got %d", len(nodes))
	}
}

func TestAPIErrorOnNotFound(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"NotFound","message":"missing"}}`))
	}))
	defer ts.Close()
	c, _ := New(Config{Server: ts.URL})
	_, err := c.ListNodes(context.Background())
	if err == nil {
		t.Fatal("expected error")
	}
	ae := err.(*APIError)
	if ae.StatusCode != 404 || ae.Code != "NotFound" {
		t.Fatalf("got %+v", ae)
	}
}
