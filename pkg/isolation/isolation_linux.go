//go:build linux

package isolation

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

const unshareBin = "/usr/bin/unshare"

// Supported returns namespace types available via unshare.
func Supported() []string {
	return []string{NsUser, NsPID, NsMount, NsNet, NsIPC, NsUTS}
}

// Apply rewrites cmd to run under unshare with the requested namespaces.
// It returns a Result describing what was configured. Callers must verify
// the result with Verify(childPID, cfg) after the child starts.
//
// Strict mode returns an error when the requested isolation cannot be
// activated. Best-effort mode applies whatever the host allows and never
// returns an error from Apply itself.
func Apply(cmd *exec.Cmd, cfg Config) (Result, error) {
	res := Result{Active: []string{}, Failed: []string{}}

	if cfg.HostUID == 0 {
		cfg.HostUID = uint32(os.Getuid())
	}
	if cfg.HostGID == 0 {
		cfg.HostGID = uint32(os.Getgid())
	}

	args := []string{}
	if cfg.UserNamespace {
		args = append(args, "--user", "--map-root-user")
	}
	if cfg.PIDNamespace {
		args = append(args, "--pid", "--fork", "--mount-proc")
	}
	if cfg.MountNamespace {
		args = append(args, "--mount")
	}
	if cfg.NetworkNamespace {
		args = append(args, "--net")
	}
	if cfg.IPCNamespace {
		args = append(args, "--ipc")
	}
	if cfg.UTSNamespace {
		args = append(args, "--uts")
	}

	// If nothing requested, leave cmd untouched.
	if len(args) == 0 {
		if cfg.Strict() {
			return res, fmt.Errorf("isolation: strict mode with no namespaces requested is not isolation")
		}
		return res, nil
	}

	// Best-effort ignores missing unshare; strict fails closed.
	if _, err := os.Stat(unshareBin); err != nil {
		if cfg.Strict() {
			return res, fmt.Errorf("unshare binary not found: %w", err)
		}
		res.Failed = append(res.Failed, "unshare")
		return res, nil
	}

	args = append(args, "--")

	// Preserve original command.
	orig := []string{cmd.Path}
	if len(cmd.Args) > 1 {
		orig = append(orig, cmd.Args[1:]...)
	}
	args = append(args, orig...)

	cmd.Path = unshareBin
	cmd.Args = append([]string{"unshare"}, args...)

	// We configured unshare; the actual namespaces are only verified after
	// the child runs.
	if cfg.UserNamespace {
		res.Active = append(res.Active, NsUser)
	}
	if cfg.PIDNamespace {
		res.Active = append(res.Active, NsPID)
	}
	if cfg.MountNamespace {
		res.Active = append(res.Active, NsMount)
	}
	if cfg.NetworkNamespace {
		res.Active = append(res.Active, NsNet)
	}
	if cfg.IPCNamespace {
		res.Active = append(res.Active, NsIPC)
	}
	if cfg.UTSNamespace {
		res.Active = append(res.Active, NsUTS)
	}
	return res, nil
}

// ApplyLimits uses prlimit on the given pid.
func ApplyLimits(pid int, cfg Config) error {
	prlimitBin := "/usr/bin/prlimit"
	if _, err := os.Stat(prlimitBin); err != nil {
		return fmt.Errorf("prlimit not found: %w", err)
	}
	args := []string{}
	if cfg.MemoryLimitBytes > 0 {
		args = append(args, fmt.Sprintf("--as=%d", cfg.MemoryLimitBytes))
	}
	if cfg.MaxOpenFiles > 0 {
		args = append(args, fmt.Sprintf("--nofile=%d", cfg.MaxOpenFiles))
	}
	if cfg.MaxProcesses > 0 {
		args = append(args, fmt.Sprintf("--nproc=%d", cfg.MaxProcesses))
	}
	if cfg.CPULimitSeconds > 0 {
		args = append(args, fmt.Sprintf("--cpu=%d", cfg.CPULimitSeconds))
	}
	if len(args) == 0 {
		return nil
	}
	args = append(args, "-p", strconv.Itoa(pid))
	cmd := exec.Command(prlimitBin, args...)
	return cmd.Run()
}

// NamespaceDiffers compares /proc namespace links.
func NamespaceDiffers(nsType string, childPID int) (bool, error) {
	self, err := os.Readlink("/proc/self/ns/" + nsType)
	if err != nil {
		return false, err
	}
	child, err := os.Readlink("/proc/" + strconv.Itoa(childPID) + "/ns/" + nsType)
	if err != nil {
		return false, err
	}
	return self != child, nil
}

// Verify checks namespaces differ for the child.
func Verify(childPID int, cfg Config) (Result, error) {
	res := Result{ChildPID: childPID, Active: []string{}, Failed: []string{}, Verified: true}
	checks := []struct {
		name    string
		enabled bool
		ns      string
	}{
		{NsUser, cfg.UserNamespace, NsUser},
		{NsPID, cfg.PIDNamespace, "pid"},
		{NsMount, cfg.MountNamespace, NsMount},
		{NsNet, cfg.NetworkNamespace, NsNet},
		{NsIPC, cfg.IPCNamespace, NsIPC},
		{NsUTS, cfg.UTSNamespace, NsUTS},
	}
	for _, c := range checks {
		if !c.enabled {
			continue
		}
		ok, err := NamespaceDiffers(c.ns, childPID)
		if err != nil || !ok {
			res.Failed = append(res.Failed, c.name)
			res.Verified = false
			if cfg.Strict() {
				return res, fmt.Errorf("namespace %s not verified: %v", c.name, err)
			}
		} else {
			res.Active = append(res.Active, c.name)
		}
	}
	return res, nil
}

// ParseUnshareOutput not used.
var _ = strings.TrimSpace
