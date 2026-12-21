// Package runtime defines Bowline's workload execution abstraction.
//
// A runtime turns an allocation into a running process or container and
// reports its state, resource usage and logs. Bowline ships two runtimes:
// "process" (direct child processes, Linux /proc metrics) and "docker" (the
// Docker CLI). New runtimes implement the Runtime interface.
package runtime

import (
	"context"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

// Spec describes one workload instance to start.
type Spec struct {
	Namespace        string
	Workload         string
	Allocation       string
	Image            string
	Command          []string
	Args             []string
	Env              map[string]string
	EnvFile          string
	RedactValues     []string
	CPULimitMilli    int64
	MemoryLimitBytes int64
	WorkDir          string
	// Isolation requests OS-level isolation for process runtimes: "none"
	// (default), "best-effort", or "strict". Strict fails safely when the
	// host cannot provide it.
	Isolation string
}

// Handle identifies a started workload instance.
type Handle struct {
	Runtime     string    `json:"runtime"`
	Allocation  string    `json:"allocation"`
	ID          string    `json:"id"`
	WorkDir     string    `json:"workDir"`
	PID         int       `json:"pid,omitempty"`
	StartTicks  uint64    `json:"startTicks,omitempty"`
	ContainerID string    `json:"containerId,omitempty"`
	StartedAt   time.Time `json:"startedAt"`
	LogFile     string    `json:"logFile,omitempty"`
}

// Usage is the last observed resource usage of a workload instance.
type Usage struct {
	CPUUsedMilli    int64 `json:"cpuUsedMilli"`
	MemoryUsedBytes int64 `json:"memoryUsedBytes"`
	ProcessCount    int   `json:"processCount,omitempty"`
}

// State is the runtime's view of a workload instance.
type State struct {
	// Phase is one of: Running, Succeeded, Failed.
	Phase         string     `json:"phase"`
	Message       string     `json:"message,omitempty"`
	PID           int        `json:"pid,omitempty"`
	ContainerID   string     `json:"containerId,omitempty"`
	ExitCode      *int       `json:"exitCode,omitempty"`
	FailureReason string     `json:"failureReason,omitempty"`
	Health        string     `json:"health,omitempty"`
	Usage         Usage      `json:"usage"`
	StartedAt     *time.Time `json:"startedAt,omitempty"`
	FinishedAt    *time.Time `json:"finishedAt,omitempty"`
}

// LogLine is one runtime log line.
type LogLine struct {
	Timestamp time.Time
	Stream    string
	Message   string
}

// Runtime executes workloads.
type Runtime interface {
	// Name returns the runtime name ("process", "docker", ...).
	Name() string
	// Probe reports whether the runtime is usable on this node.
	Probe(ctx context.Context) (available bool, version string, message string)
	// Start creates and starts a workload instance.
	Start(ctx context.Context, spec Spec) (Handle, error)
	// Inspect returns the current state of an instance.
	Inspect(ctx context.Context, h Handle) (State, error)
	// Logs returns new log lines after cursor and the next cursor.
	Logs(ctx context.Context, h Handle, cursor string) ([]LogLine, string, error)
	// Stop asks the instance to stop, waiting up to grace before force kill.
	Stop(ctx context.Context, h Handle, grace time.Duration) error
	// Remove deletes the instance and its runtime artifacts.
	Remove(ctx context.Context, h Handle) error
}

// Info describes a runtime for node status reporting.
func Info(r Runtime, ctx context.Context) v1.RuntimeInfo {
	ok, version, msg := r.Probe(ctx)
	return v1.RuntimeInfo{Name: r.Name(), Version: version, Available: ok, Message: msg}
}
