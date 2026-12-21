//go:build linux

package isolation

import (
	"bytes"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func hostNS(ns string) string {
	s, _ := os.Readlink("/proc/self/ns/" + ns)
	return s
}

func TestPIDNamespaceIsolation(t *testing.T) {
	cfg := Config{UserNamespace: true, PIDNamespace: true, Mode: "best-effort"}
	cmd := exec.Command("/bin/sh", "-c", "echo $$")
	if _, err := Apply(cmd, cfg); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatalf("run: %v", err)
	}
	if strings.TrimSpace(out.String()) != "1" {
		t.Fatalf("expected pid 1 in new pid namespace, got %q", out.String())
	}
}

func TestMountNamespaceDiffers(t *testing.T) {
	cfg := Config{UserNamespace: true, MountNamespace: true, Mode: "best-effort"}
	cmd := exec.Command("/bin/sh", "-c", "readlink /proc/self/ns/mnt")
	if _, err := Apply(cmd, cfg); err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	got := strings.TrimSpace(string(out))
	if got == hostNS("mnt") {
		t.Fatalf("mount namespace did not differ: %s", got)
	}
}

func TestUserNamespaceMapsRoot(t *testing.T) {
	cfg := Config{UserNamespace: true, Mode: "best-effort"}
	cmd := exec.Command("/bin/sh", "-c", "id -u")
	if _, err := Apply(cmd, cfg); err != nil {
		t.Fatal(err)
	}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(out)) != "0" {
		t.Fatalf("expected uid 0 in user namespace, got %q", string(out))
	}
}

func TestApplyLimitsNoError(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", "sleep 2")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	cfg := Config{MemoryLimitBytes: 64 * 1024 * 1024, MaxOpenFiles: 64, Mode: "best-effort"}
	if err := ApplyLimits(cmd.Process.Pid, cfg); err != nil {
		t.Fatalf("apply limits: %v", err)
	}
}

func TestBestEffortDoesNotError(t *testing.T) {
	cfg := Config{UserNamespace: true, NetworkNamespace: true, Mode: "best-effort"}
	cmd := exec.Command("/bin/true")
	if _, err := Apply(cmd, cfg); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
