package agent

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/pkg/runtime"
)

func TestStateRoundTrip(t *testing.T) {
	dir := t.TempDir()
	a := &Agent{cfg: Config{DataDir: dir, Name: "node1"}, managed: map[string]*managedAlloc{}, logger: slog.Default()}
	// logger nil would panic in loadPersisted? It calls a.logger.Info only if count>0. Use slog default via helper? Set logger.
	a.logger = nil
	// We'll avoid logger by not loading count? Instead set a logger via slog? Import would be needed. Skip logging by ensuring count 0? We will have count 1, so logger.Info called. Use a minimal logger.
	// Use os.Stderr? Instead, set logger to slog.Default() requires import. Add import.
	m := &managedAlloc{
		key: "default/w", ns: "default", name: "w", workload: "wl", restartCount: 2,
		handle: runtime.Handle{Runtime: "process", Allocation: "w", ID: "123", PID: 123},
		cursor: "cur", phase: "Running",
	}
	a.managed[m.key] = m
	a.saveState(m)

	// fresh agent
	a2 := &Agent{cfg: Config{DataDir: dir, Name: "node1"}, managed: map[string]*managedAlloc{}, logger: slog.Default()}
	a2.loadPersisted()
	if len(a2.managed) != 1 {
		t.Fatalf("expected 1 adopted, got %d", len(a2.managed))
	}
	am := a2.managed["default/w"]
	if am == nil || am.handle.PID != 123 || am.cursor != "cur" || am.restartCount != 2 {
		t.Fatalf("state mismatch: %+v", am)
	}
	// cleanup
	_ = os.RemoveAll(filepath.Join(dir, "state"))
	_ = v1.DefaultNamespace
}
