//go:build !linux

package runtime

import (
	"fmt"
	"os/exec"
)

type IsolationLevel string

const (
	IsolationNone       IsolationLevel = "none"
	IsolationBestEffort IsolationLevel = "best-effort"
	IsolationStrict     IsolationLevel = "strict"
)

func isolationAvailable() bool { return false }

func applyProcessIsolation(cmd *exec.Cmd, spec Spec) error {
	level := IsolationLevel(spec.Isolation)
	if level == "" {
		level = IsolationNone
	}
	switch level {
	case IsolationNone, IsolationBestEffort:
		return nil
	case IsolationStrict:
		return fmt.Errorf("process runtime: strict isolation unavailable on %s", "this platform")
	default:
		return fmt.Errorf("process runtime: unknown isolation level %q", level)
	}
}
