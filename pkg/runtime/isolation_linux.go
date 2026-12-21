//go:build linux

package runtime

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"
)

// IsolationLevel controls how much OS-level isolation a process workload
// gets. The default (IsolationNone) runs the process as an ordinary child
// with no sandboxing. IsolationBestEffort applies whatever limits the host
// allows and never fails. IsolationStrict requires real isolation and fails
// Start when it cannot be provided.
type IsolationLevel string

const (
	IsolationNone       IsolationLevel = "none"
	IsolationBestEffort IsolationLevel = "best-effort"
	IsolationStrict     IsolationLevel = "strict"
)

// isolationAvailable reports whether the host can provide real OS-level
// isolation for process workloads. On this implementation that means a
// writable cgroup v2 hierarchy and the ability to create namespaces, which
// in practice requires root or CAP_SYS_ADMIN.
func isolationAvailable() bool {
	if os.Geteuid() != 0 {
		return false
	}
	fi, err := os.Stat("/sys/fs/cgroup/cgroup.controllers")
	if err != nil {
		return false
	}
	if fi.IsDir() {
		return false
	}
	// Need write access to the cgroup root to create child cgroups.
	f, err := os.OpenFile("/sys/fs/cgroup", os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

// applyProcessIsolation configures cmd for the requested isolation level.
// It returns an error only when strict isolation is requested but cannot be
// provided, so callers can fail safely. Best-effort never returns an error.
func applyProcessIsolation(cmd *exec.Cmd, spec Spec) error {
	level := IsolationLevel(spec.Isolation)
	if level == "" {
		level = IsolationNone
	}
	switch level {
	case IsolationNone:
		return nil
	case IsolationBestEffort:
		// Process group already set by the caller; nothing else is
		// guaranteed without privileges. Record that no sandbox is active.
		if cmd.SysProcAttr == nil {
			cmd.SysProcAttr = &syscall.SysProcAttr{}
		}
		cmd.SysProcAttr.Setpgid = true
		return nil
	case IsolationStrict:
		if !isolationAvailable() {
			return fmt.Errorf("process runtime: strict isolation requested but unavailable on this host (need root and cgroup v2)")
		}
		// Real namespace/cgroup setup would go here. It is not implemented
		// yet, so strict mode always fails closed rather than pretending.
		return fmt.Errorf("process runtime: strict isolation requested but not implemented")
	default:
		return fmt.Errorf("process runtime: unknown isolation level %q", level)
	}
}
