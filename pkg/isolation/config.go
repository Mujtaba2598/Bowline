// Package isolation provides OS-level workload isolation primitives for
// Bowline. It is additive and does not modify the existing runtime package.
// Integration with pkg/runtime requires changes documented in
// docs/ISOLATION_INTEGRATION.md.
package isolation

import "time"

// Config describes the isolation requested for one workload process.
type Config struct {
	// Namespaces to create. Each is best-effort under best-effort mode and
	// required under strict mode.
	UserNamespace    bool
	PIDNamespace     bool
	MountNamespace   bool
	NetworkNamespace bool
	IPCNamespace     bool
	UTSNamespace     bool

	// UID/GID mapping for the user namespace. When zero, the current user is
	// mapped to root inside the namespace.
	ContainerUID uint32
	ContainerGID uint32
	HostUID      uint32
	HostGID      uint32

	// NoNewPrivileges sets PR_SET_NO_NEW_PRIVS in the child.
	NoNewPrivileges bool

	// Resource limits applied to the child after start.
	CPULimitSeconds  int
	MemoryLimitBytes int64
	MaxOpenFiles     uint64
	MaxProcesses     uint64

	// Mode is "best-effort" or "strict".
	Mode string

	// Timeout for operations.
	Timeout time.Duration
}

// Result reports which restrictions were actually activated.
type Result struct {
	Active   []string
	Failed   []string
	ChildPID int
	Verified bool
}

// BestEffort reports whether Mode == "best-effort".
func (c Config) BestEffort() bool { return c.Mode != "strict" }

// Strict reports whether Mode == "strict".
func (c Config) Strict() bool { return c.Mode == "strict" }

// Namespace identifiers.
const (
	NsUser  = "user"
	NsPID   = "pid"
	NsMount = "mnt"
	NsNet   = "net"
	NsIPC   = "ipc"
	NsUTS   = "uts"
)
