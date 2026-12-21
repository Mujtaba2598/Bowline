//go:build !linux

package isolation

import (
	"fmt"
	"os/exec"
)

func Supported() []string { return nil }

func Apply(cmd *exec.Cmd, cfg Config) (Result, error) {
	if cfg.Strict() {
		return Result{}, fmt.Errorf("isolation: not supported on this platform")
	}
	return Result{}, nil
}

func ApplyLimits(pid int, cfg Config) error { return nil }

func NamespaceDiffers(nsType string, childPID int) (bool, error) {
	return false, fmt.Errorf("not supported")
}

func Verify(childPID int, cfg Config) (Result, error) {
	return Result{}, fmt.Errorf("not supported")
}
