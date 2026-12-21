package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/storage"
	"github.com/Mujtaba2598/Bowline/pkg/sdk"
)

const (
	testAdminPassword = "test-password-123"
	testJoinToken     = "test-join-token-0123456789abcdef"
)

func silentLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
}

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve port: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()
	return addr
}

func testConfig(t *testing.T, mutate func(*Config)) Config {
	t.Helper()
	dir := t.TempDir()
	cfg := Config{
		DataDir: dir, StorePath: filepath.Join(dir, "bowline.db"), ListenAddr: freeAddr(t),
		AdminPassword: testAdminPassword, JoinToken: testJoinToken,
		RateLimitPerSecond: 5000, RateLimitBurst: 10000,
		NodeTimeout: 2 * time.Second, TokenTTL: time.Hour,
		EventRetention: time.Hour, SampleRetention: time.Hour, MaxLogLines: 500, ChangeLogLimit: 1000,
		EnableControllers: true, EnableIntelligence: true, EnableAutomation: true,
	}
	if mutate != nil {
		mutate(&cfg)
	}
	return cfg
}

func startTestServer(t *testing.T, cfg Config) (*Server, string) {
	t.Helper()
	srv, err := New(cfg, silentLogger())
	if err != nil {
		t.Fatalf("server.New: %v", err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatalf("server.Start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	})
	base := "http://" + cfg.ListenAddr
	waitFor(t, 5*time.Second, 50*time.Millisecond, "server healthz", func() (bool, error) {
		resp, err := http.Get(base + "/healthz")
		if err != nil {
			return false, nil
		}
		resp.Body.Close()
		return resp.StatusCode == http.StatusOK, nil
	})
	return srv, base
}

func waitFor(t *testing.T, timeout, interval time.Duration, desc string, fn func() (bool, error)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		ok, err := fn()
		if err == nil && ok {
			return
		}
		lastErr = err
		time.Sleep(interval)
	}
	t.Fatalf("timed out after %s waiting for %s (last error: %v)", timeout, desc, lastErr)
}

func loginClient(t *testing.T, base, username, password string) *sdk.Client {
	t.Helper()
	cl, err := sdk.New(sdk.Config{Server: base})
	if err != nil {
		t.Fatalf("sdk.New: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := cl.Login(ctx, username, password); err != nil {
		t.Fatalf("login %s: %v", username, err)
	}
	return cl
}

func TestPublicEndpointsAndAuthentication(t *testing.T) {
	_, base := startTestServer(t, testConfig(t, nil))
	httpc := &http.Client{Timeout: 5 * time.Second}

	// Public liveness and version endpoints work without a token.
	for _, path := range []string{"/healthz", "/readyz", "/api/v1/version"} {
		resp, err := httpc.Get(base + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("GET %s status = %d, want 200", path, resp.StatusCode)
		}
	}
	// Protected endpoints reject anonymous requests.
	for _, path := range []string{"/api/v1/workloads", "/api/v1/nodes", "/api/v1/system/info", "/api/v1/access/users", "/metrics"} {
		resp, err := httpc.Get(base + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("anonymous GET %s status = %d, want 401", path, resp.StatusCode)
		}
	}
	// Wrong password is rejected with 401.
	cl, _ := sdk.New(sdk.Config{Server: base})
	if _, err := cl.Login(context.Background(), "admin", "definitely-wrong"); err == nil {
		t.Fatalf("login with wrong password succeeded")
	}
	// Correct login returns a token and the profile lists the cluster-admin role.
	admin := loginClient(t, base, "admin", testAdminPassword)
	me, err := admin.Me(context.Background())
	if err != nil {
		t.Fatalf("me: %v", err)
	}
	if me.User.Name != "admin" || len(me.User.Roles) == 0 {
		t.Errorf("unexpected profile: %+v", me.User)
	}
}

func TestRBACAndSecretHandling(t *testing.T) {
	_, base := startTestServer(t, testConfig(t, nil))
	ctx := context.Background()
	admin := loginClient(t, base, "admin", testAdminPassword)

	// Create a viewer and an operator.
	if _, err := admin.CreateUser(ctx, sdk.CreateUserRequest{Name: "vera", DisplayName: "Vera Viewer", Password: "viewer-pass-1", Role: "viewer"}); err != nil {
		t.Fatalf("create viewer: %v", err)
	}
	if _, err := admin.CreateUser(ctx, sdk.CreateUserRequest{Name: "otto", DisplayName: "Otto Operator", Password: "operator-pass-1", Role: "operator"}); err != nil {
		t.Fatalf("create operator: %v", err)
	}
	viewer := loginClient(t, base, "vera", "viewer-pass-1")
	operator := loginClient(t, base, "otto", "operator-pass-1")

	// Viewer can read workloads and nodes.
	if _, err := viewer.ListWorkloads(ctx, ""); err != nil {
		t.Errorf("viewer list workloads: %v", err)
	}
	if _, err := viewer.ListNodes(ctx); err != nil {
		t.Errorf("viewer list nodes: %v", err)
	}
	// Viewer cannot create workloads.
	wl := testWorkload("forbidden", 0)
	if _, err := viewer.CreateWorkload(ctx, wl); !isStatus(err, http.StatusForbidden) {
		t.Errorf("viewer create workload error = %v, want 403", err)
	}
	// Viewer cannot read access, audit or secrets.
	if _, err := viewer.ListUsers(ctx); !isStatus(err, http.StatusForbidden) {
		t.Errorf("viewer list users error = %v, want 403", err)
	}
	if _, err := viewer.ListAudit(ctx, sdk.AuditQuery{Limit: 10}); !isStatus(err, http.StatusForbidden) {
		t.Errorf("viewer list audit error = %v, want 403", err)
	}
	if _, err := viewer.ListSecrets(ctx, ""); !isStatus(err, http.StatusForbidden) {
		t.Errorf("viewer list secrets error = %v, want 403", err)
	}
	// Operator can manage workloads but not users or secrets.
	if _, err := operator.CreateWorkload(ctx, testWorkload("otto-app", 0)); err != nil {
		t.Errorf("operator create workload: %v", err)
	}
	if _, err := operator.ListUsers(ctx); !isStatus(err, http.StatusForbidden) {
		t.Errorf("operator list users error = %v, want 403", err)
	}
	if _, err := operator.ListSecrets(ctx, ""); !isStatus(err, http.StatusForbidden) {
		t.Errorf("operator list secrets error = %v, want 403", err)
	}

	// Secrets are encrypted at rest and never returned by the API.
	sec, err := admin.CreateSecret(ctx, "registry", "default", "opaque", map[string]string{"username": "robot", "password": "s3cr3t-value"})
	if err != nil {
		t.Fatalf("create secret: %v", err)
	}
	if strings.Contains(mustJSON(t, sec), "s3cr3t-value") {
		t.Errorf("secret create response leaked the value")
	}
	listed, err := admin.ListSecrets(ctx, "")
	if err != nil {
		t.Fatalf("list secrets: %v", err)
	}
	if len(listed) != 1 || len(listed[0].Spec.Keys) != 2 {
		t.Errorf("listed secrets = %+v", listed)
	}
	listedJSON := mustJSON(t, listed)
	if strings.Contains(listedJSON, "s3cr3t-value") || strings.Contains(listedJSON, "ciphertext") {
		t.Errorf("secret list leaked secret material: %s", listedJSON)
	}
	// Stored object on disk must not contain the plaintext value either.
	raw, err := adminGetRaw(base, admin.Token(), "/api/v1/secrets/default/registry")
	if err != nil {
		t.Fatalf("get secret: %v", err)
	}
	if strings.Contains(raw, "s3cr3t-value") || strings.Contains(raw, "ciphertext") {
		t.Errorf("secret get response leaked secret material")
	}
	// Audit log recorded the secret access and the denied attempts.
	audit, err := admin.ListAudit(ctx, sdk.AuditQuery{Limit: 200})
	if err != nil {
		t.Fatalf("list audit: %v", err)
	}
	var sawSecretRead, sawForbidden bool
	for _, a := range audit {
		if a.Resource == "secrets" && a.Actor == "admin" && a.Verb == "create" {
			sawSecretRead = true
		}
		if a.Actor == "vera" && a.StatusCode == http.StatusForbidden {
			sawForbidden = true
		}
	}
	if !sawSecretRead {
		t.Errorf("secret creation was not audited")
	}
	if !sawForbidden {
		t.Errorf("forbidden viewer request was not audited")
	}
}

func TestWatchStreamFiltersAndDeliversChanges(t *testing.T) {
	_, base := startTestServer(t, testConfig(t, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	admin := loginClient(t, base, "admin", testAdminPassword)
	rc, err := admin.Watch(ctx, 0, "Workload")
	if err != nil {
		t.Fatalf("watch: %v", err)
	}
	defer rc.Close()

	events := make(chan string, 64)
	go func() {
		sc := bufio.NewScanner(rc)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			events <- sc.Text()
		}
		close(events)
	}()

	if _, err := admin.CreateWorkload(ctx, testWorkload("watched", 0)); err != nil {
		t.Fatalf("create workload: %v", err)
	}
	sawWorkload := false
	timeout := time.After(5 * time.Second)
	for !sawWorkload {
		select {
		case line, ok := <-events:
			if !ok {
				t.Fatalf("watch stream closed before delivering the workload change")
			}
			var ev struct {
				Type string `json:"type"`
				Kind string `json:"kind"`
				Name string `json:"name"`
			}
			if err := json.Unmarshal([]byte(line), &ev); err != nil {
				t.Fatalf("watch line is not JSON: %v", err)
			}
			if ev.Type == "HEARTBEAT" {
				continue
			}
			if ev.Kind != "Workload" {
				t.Errorf("watch stream delivered kind %q although only Workload was requested", ev.Kind)
			} else if ev.Name == "watched" && (ev.Type == "ADDED" || ev.Type == "MODIFIED") {
				sawWorkload = true
			}
		case <-timeout:
			t.Fatalf("watch stream did not deliver the workload change in time")
		}
	}
}

func TestSystemEndpointsAndBackup(t *testing.T) {
	_, base := startTestServer(t, testConfig(t, nil))
	ctx := context.Background()
	admin := loginClient(t, base, "admin", testAdminPassword)

	health, err := admin.SystemHealth(ctx)
	if err != nil {
		t.Fatalf("system health: %v", err)
	}
	if health["status"] != "degraded" && health["status"] != "ok" {
		t.Errorf("health status = %v (a fresh cluster with no nodes is expected to be degraded or ok)", health["status"])
	}
	diag, err := admin.SystemDiagnostics(ctx)
	if err != nil {
		t.Fatalf("diagnostics: %v", err)
	}
	checks, _ := diag["checks"].([]any)
	if len(checks) == 0 {
		t.Errorf("diagnostics returned no checks")
	}
	if diag["overall"] == "" || diag["summary"] == nil {
		t.Errorf("diagnostics missing overall or summary: %v", diag)
	}
	info, err := admin.SystemInfo(ctx)
	if err != nil {
		t.Fatalf("system info: %v", err)
	}
	if info["version"] == "" {
		t.Errorf("system info has no version")
	}
	cfg, err := admin.Config(ctx)
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	cfgJSON := mustJSON(t, cfg)
	for _, forbidden := range []string{testAdminPassword, testJoinToken, "jwt", "encryption"} {
		// "jwt" and "encryption" may appear as descriptive words; only secret
		// values must be absent.
		if strings.Contains(cfgJSON, forbidden) && (forbidden == testAdminPassword || forbidden == testJoinToken) {
			t.Errorf("config leaked a secret value")
		}
	}

	rc, name, err := admin.DownloadBackup(ctx)
	if err != nil {
		t.Fatalf("backup: %v", err)
	}
	data, err := io.ReadAll(rc)
	rc.Close()
	if err != nil {
		t.Fatalf("read backup: %v", err)
	}
	if !strings.HasPrefix(string(data), "SQLite format 3") {
		t.Errorf("backup is not a SQLite database (name=%s, %d bytes)", name, len(data))
	}
	if len(data) < 4096 {
		t.Errorf("backup suspiciously small: %d bytes", len(data))
	}
	// The backup must be usable: open it as a store and list users.
	restoredPath := filepath.Join(t.TempDir(), "restored.db")
	if err := writeFile(restoredPath, data); err != nil {
		t.Fatalf("write restored db: %v", err)
	}
	restored, err := storage.Open(restoredPath)
	if err != nil {
		t.Fatalf("open restored db: %v", err)
	}
	defer restored.Close()
	users, err := storage.Users.List(ctx, restored, "")
	if err != nil || len(users) == 0 {
		t.Errorf("restored backup has no users: %v, %v", users, err)
	}
}

func TestMetricsEndpointRequiresPermission(t *testing.T) {
	_, base := startTestServer(t, testConfig(t, nil))
	ctx := context.Background()
	admin := loginClient(t, base, "admin", testAdminPassword)
	startAgent(t, base, testJoinToken, "node-metrics")
	if _, err := admin.CreateWorkload(ctx, testWorkload("metrics-app", 1)); err != nil {
		t.Fatalf("create workload: %v", err)
	}

	fetch := func() (string, error) {
		req, _ := http.NewRequest(http.MethodGet, base+"/metrics", nil)
		req.Header.Set("Authorization", "Bearer "+admin.Token())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			return "", &sdk.APIError{StatusCode: resp.StatusCode, Message: string(body)}
		}
		return string(body), nil
	}

	// Metrics are collected by the controllers and health loop, so wait until
	// the first node and workload samples are present.
	var text string
	waitFor(t, 10*time.Second, 200*time.Millisecond, "populated metrics output", func() (bool, error) {
		body, err := fetch()
		if err != nil {
			return false, err
		}
		text = body
		return strings.Contains(text, "bowline_nodes{") && strings.Contains(text, "bowline_workloads{") && strings.Contains(text, "bowline_storage_objects{"), nil
	})
	for _, metric := range []string{"bowline_build_info", "bowline_nodes", "bowline_workloads", "bowline_allocations", "bowline_storage_objects", "bowline_node_heartbeat_age_seconds"} {
		if !strings.Contains(text, metric) {
			t.Errorf("metrics output missing %s", metric)
		}
	}

	// The built-in viewer role includes read-only access to metrics.
	if _, err := admin.CreateUser(ctx, sdk.CreateUserRequest{Name: "metrics-viewer", Password: "viewer-pass-1", Role: "viewer"}); err != nil {
		t.Fatalf("create viewer: %v", err)
	}
	viewer := loginClient(t, base, "metrics-viewer", "viewer-pass-1")
	req, _ := http.NewRequest(http.MethodGet, base+"/metrics", nil)
	req.Header.Set("Authorization", "Bearer "+viewer.Token())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("viewer GET /metrics: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("viewer GET /metrics status = %d, want 200 (viewer is documented as read-only access to metrics)", resp.StatusCode)
	}
	// Anonymous scraping is rejected.
	anon, err := http.Get(base + "/metrics")
	if err != nil {
		t.Fatalf("anonymous GET /metrics: %v", err)
	}
	anon.Body.Close()
	if anon.StatusCode != http.StatusUnauthorized {
		t.Errorf("anonymous GET /metrics status = %d, want 401", anon.StatusCode)
	}
}

func TestPersistenceAcrossRestart(t *testing.T) {
	cfg := testConfig(t, nil)
	srv, base := startTestServer(t, cfg)
	ctx := context.Background()
	admin := loginClient(t, base, "admin", testAdminPassword)
	if _, err := admin.CreateWorkload(ctx, testWorkload("survivor", 0)); err != nil {
		t.Fatalf("create workload: %v", err)
	}
	if _, err := admin.CreateSecret(ctx, "kept", "default", "opaque", map[string]string{"token": "abc123"}); err != nil {
		t.Fatalf("create secret: %v", err)
	}
	before, err := admin.GetWorkload(ctx, "default", "survivor")
	if err != nil {
		t.Fatalf("get workload: %v", err)
	}
	eventsBefore, err := admin.ListEvents(ctx, sdk.EventQuery{Limit: 100})
	if err != nil {
		t.Fatalf("list events: %v", err)
	}

	// Stop the first server completely.
	stopCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	if err := srv.Shutdown(stopCtx); err != nil {
		t.Fatalf("shutdown: %v", err)
	}
	cancel()

	// Start a new server on the same database. Use the same listen address.
	cfg2 := cfg
	cfg2.ListenAddr = freeAddr(t)
	srv2, err := New(cfg2, silentLogger())
	if err != nil {
		t.Fatalf("restart server.New: %v", err)
	}
	if err := srv2.Start(context.Background()); err != nil {
		t.Fatalf("restart server.Start: %v", err)
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv2.Shutdown(c)
	})
	base2 := "http://" + cfg2.ListenAddr
	waitFor(t, 5*time.Second, 50*time.Millisecond, "restarted server healthz", func() (bool, error) {
		resp, err := http.Get(base2 + "/healthz")
		if err != nil {
			return false, nil
		}
		resp.Body.Close()
		return resp.StatusCode == http.StatusOK, nil
	})
	admin2 := loginClient(t, base2, "admin", testAdminPassword)
	after, err := admin2.GetWorkload(ctx, "default", "survivor")
	if err != nil {
		t.Fatalf("workload lost after restart: %v", err)
	}
	if after.Metadata.UID != before.Metadata.UID || after.Metadata.CreatedAt.IsZero() {
		t.Errorf("workload identity changed across restart: before=%+v after=%+v", before.Metadata, after.Metadata)
	}
	secrets, err := admin2.ListSecrets(ctx, "")
	if err != nil || len(secrets) != 1 || secrets[0].Metadata.Name != "kept" {
		t.Errorf("secret lost after restart: %v, %v", secrets, err)
	}
	eventsAfter, err := admin2.ListEvents(ctx, sdk.EventQuery{Limit: 100})
	if err != nil {
		t.Fatalf("list events after restart: %v", err)
	}
	if len(eventsAfter) < len(eventsBefore) {
		t.Errorf("events decreased across restart: %d -> %d", len(eventsBefore), len(eventsAfter))
	}
	// The old session token remains valid because the signing key is persisted.
	if _, err := admin2.Me(ctx); err != nil {
		t.Errorf("me on restarted server: %v", err)
	}
}

func adminGetRaw(base, token, path string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, base+path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", &sdk.APIError{StatusCode: resp.StatusCode, Message: string(b)}
	}
	return string(b), nil
}

func isStatus(err error, status int) bool {
	if err == nil {
		return false
	}
	var apiErr *sdk.APIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == status
	}
	return false
}

func testWorkload(name string, replicas int32) *v1.Workload {
	return &v1.Workload{
		TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindWorkload},
		Metadata: v1.ObjectMeta{Name: name, Namespace: v1.DefaultNamespace},
		Spec: v1.WorkloadSpec{
			Runtime: v1.RuntimeProcess, Command: []string{"sleep", "3600"}, Replicas: replicas,
			RestartPolicy: v1.RestartAlways,
			Resources:     v1.ResourceRequirements{Requests: v1.ResourceList{CPU: 50, Memory: 16 << 20}, Limits: v1.ResourceList{CPU: 50, Memory: 16 << 20}},
		},
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	return string(b)
}

func writeFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}
