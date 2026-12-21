package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"
)

// execRunner runs a command and returns stdout and stderr. It is replaced in
// tests to verify the exact runtime commands.
type execRunner func(ctx context.Context, name string, args ...string) (stdout string, stderr string, err error)

func defaultRunner(ctx context.Context, name string, args ...string) (string, string, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var out, errb strings.Builder
	cmd.Stdout = &out
	cmd.Stderr = &errb
	err := cmd.Run()
	return out.String(), errb.String(), err
}

// DockerRuntime runs workloads as Docker containers through the Docker CLI.
// It is available when a Docker daemon is reachable from the agent.
type DockerRuntime struct {
	bin string
	run execRunner
}

// NewDockerRuntime creates a Docker runtime that uses the docker CLI on PATH.
func NewDockerRuntime() *DockerRuntime {
	return &DockerRuntime{bin: "docker", run: defaultRunner}
}

func (d *DockerRuntime) Name() string { return "docker" }

func (d *DockerRuntime) Probe(ctx context.Context) (bool, string, string) {
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out, errOut, err := d.run(pctx, d.bin, "version", "--format", "{{.Server.Version}}")
	if err != nil {
		msg := strings.TrimSpace(errOut)
		if msg == "" {
			msg = err.Error()
		}
		return false, "", "docker daemon is not reachable: " + firstLine(msg)
	}
	version := strings.TrimSpace(out)
	if version == "" {
		return false, "", "docker daemon returned an empty version"
	}
	return true, version, ""
}

func dockerContainerName(allocation string) string {
	return "bowline-" + allocation
}

// BuildRunArgs builds the `docker run` arguments for a workload spec. It is
// exported for tests and documentation.
func BuildRunArgs(spec Spec) ([]string, error) {
	name := dockerContainerName(spec.Allocation)
	if spec.Allocation == "" {
		return nil, errors.New("docker runtime: allocation name is required")
	}
	if len(name) > 63 {
		return nil, fmt.Errorf("docker runtime: container name %q is longer than 63 characters", name)
	}
	if strings.TrimSpace(spec.Image) == "" {
		return nil, errors.New("docker runtime: image is required")
	}
	args := []string{
		"run", "-d",
		"--name", name,
		"--label", "bowline.managed=true",
		"--label", "bowline.allocation=" + spec.Allocation,
		"--label", "bowline.workload=" + spec.Workload,
		"--label", "bowline.namespace=" + spec.Namespace,
	}
	if spec.MemoryLimitBytes > 0 {
		args = append(args, "--memory", strconv.FormatInt(spec.MemoryLimitBytes, 10), "--memory-swap", strconv.FormatInt(spec.MemoryLimitBytes, 10))
	}
	if spec.CPULimitMilli > 0 {
		args = append(args, "--cpus", strconv.FormatFloat(float64(spec.CPULimitMilli)/1000.0, 'f', 3, 64))
	}
	keys := make([]string, 0, len(spec.Env))
	for k := range spec.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "-e", k+"="+spec.Env[k])
	}
	if spec.EnvFile != "" {
		args = append(args, "--env-file", spec.EnvFile)
	}
	var cmdArgs []string
	if len(spec.Command) > 0 {
		args = append(args, "--entrypoint", spec.Command[0])
		cmdArgs = append(cmdArgs, spec.Command[1:]...)
	}
	args = append(args, spec.Image)
	args = append(args, cmdArgs...)
	args = append(args, spec.Args...)
	return args, nil
}

func (d *DockerRuntime) Start(ctx context.Context, spec Spec) (Handle, error) {
	args, err := BuildRunArgs(spec)
	if err != nil {
		return Handle{}, err
	}
	out, errOut, err := d.run(ctx, d.bin, args...)
	if err != nil {
		msg := strings.TrimSpace(errOut)
		if msg == "" {
			msg = err.Error()
		}
		return Handle{}, fmt.Errorf("docker runtime: start container: %s", firstLine(msg))
	}
	startedAt := time.Now().UTC()
	if inspectOut, _, err := d.run(ctx, d.bin, "inspect", "--format", "{{.State.StartedAt}}", dockerContainerName(spec.Allocation)); err == nil {
		if t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(inspectOut)); err == nil && !t.IsZero() {
			startedAt = t.UTC()
		}
	}
	return Handle{
		Runtime:     d.Name(),
		Allocation:  spec.Allocation,
		ID:          strings.TrimSpace(out),
		ContainerID: strings.TrimSpace(out),
		StartedAt:   startedAt,
	}, nil
}

type dockerInspectState struct {
	ID    string `json:"Id"`
	Name  string `json:"Name"`
	State struct {
		Status     string `json:"Status"`
		Running    bool   `json:"Running"`
		ExitCode   int    `json:"ExitCode"`
		OOMKilled  bool   `json:"OOMKilled"`
		StartedAt  string `json:"StartedAt"`
		FinishedAt string `json:"FinishedAt"`
		Health     *struct {
			Status string `json:"Status"`
		} `json:"Health"`
	} `json:"State"`
}

func (d *DockerRuntime) Inspect(ctx context.Context, h Handle) (State, error) {
	out, errOut, err := d.run(ctx, d.bin, "inspect", "--format", "{{json .}}", dockerContainerName(h.Allocation))
	if err != nil {
		if strings.Contains(strings.ToLower(errOut), "no such") {
			st := State{Phase: "Failed", FailureReason: "NotFound", Message: "container no longer exists", Health: "Unknown"}
			return st, nil
		}
		return State{}, fmt.Errorf("docker runtime: inspect: %s", firstLine(strings.TrimSpace(errOut+" "+err.Error())))
	}
	var ins dockerInspectState
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &ins); err != nil {
		return State{}, fmt.Errorf("docker runtime: parse inspect output: %w", err)
	}
	st := State{ContainerID: ins.ID}
	if t, err := time.Parse(time.RFC3339Nano, ins.State.StartedAt); err == nil && !t.IsZero() {
		st.StartedAt = &t
	}
	if t, err := time.Parse(time.RFC3339Nano, ins.State.FinishedAt); err == nil && !t.IsZero() {
		st.FinishedAt = &t
	}
	if ins.State.Health != nil {
		switch ins.State.Health.Status {
		case "healthy":
			st.Health = "Healthy"
		case "unhealthy":
			st.Health = "Unhealthy"
		default:
			st.Health = "Unknown"
		}
	}
	switch {
	case ins.State.Running:
		st.Phase = "Running"
		if st.Health == "" {
			st.Health = "Healthy"
		}
		if u, ok := d.stats(ctx, h.Allocation); ok {
			st.Usage = u
		}
	case ins.State.Status == "exited" || ins.State.Status == "dead":
		code := ins.State.ExitCode
		st.ExitCode = &code
		st.Phase = "Failed"
		st.FailureReason = "ExitNonZero"
		if ins.State.OOMKilled {
			st.FailureReason = "OOMKilled"
			st.Message = "container was killed by the kernel out-of-memory killer"
		}
		if code == 0 {
			st.Phase = "Succeeded"
			st.FailureReason = ""
			st.Message = "container exited with code 0"
		} else {
			st.Message = fmt.Sprintf("container exited with code %d", code)
		}
		if st.Health == "" {
			st.Health = "Unknown"
		}
	default:
		st.Phase = "Failed"
		st.FailureReason = "NotRunning"
		st.Message = fmt.Sprintf("container is in state %q", ins.State.Status)
	}
	return st, nil
}

func (d *DockerRuntime) stats(ctx context.Context, allocation string) (Usage, bool) {
	out, _, err := d.run(ctx, d.bin, "stats", "--no-stream", "--format", "{{.CPUPerc}}|{{.MemUsage}}", dockerContainerName(allocation))
	if err != nil {
		return Usage{}, false
	}
	parts := strings.Split(strings.TrimSpace(out), "|")
	if len(parts) != 2 {
		return Usage{}, false
	}
	u := Usage{ProcessCount: 1}
	u.CPUUsedMilli = int64(parsePercent(parts[0]) * 10) // 1% = 10 millicores
	memField := strings.TrimSpace(strings.Split(parts[1], "/")[0])
	u.MemoryUsedBytes = parseDockerSize(memField)
	return u, true
}

func parsePercent(s string) float64 {
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return f
}

func parseDockerSize(s string) int64 {
	s = strings.TrimSpace(s)
	units := []struct {
		suffix string
		mult   float64
	}{
		{"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10},
		{"GB", 1e9}, {"MB", 1e6}, {"kB", 1e3}, {"B", 1},
	}
	for _, u := range units {
		if strings.HasSuffix(s, u.suffix) {
			num := strings.TrimSpace(strings.TrimSuffix(s, u.suffix))
			if f, err := strconv.ParseFloat(num, 64); err == nil {
				return int64(f * u.mult)
			}
			return 0
		}
	}
	return 0
}

func (d *DockerRuntime) Logs(ctx context.Context, h Handle, cursor string) ([]LogLine, string, error) {
	args := []string{"logs", "--timestamps"}
	if cursor != "" {
		args = append(args, "--since", cursor)
	}
	args = append(args, dockerContainerName(h.Allocation))
	out, errOut, err := d.run(ctx, d.bin, args...)
	if err != nil {
		// A stopped container still returns its logs on stdout; a missing
		// container is not an error for log collection.
		if strings.TrimSpace(out) == "" && strings.TrimSpace(errOut) == "" {
			return nil, cursor, nil
		}
	}
	var cursorTime time.Time
	if cursor != "" {
		cursorTime, _ = time.Parse(time.RFC3339Nano, cursor)
	}
	type parsed struct {
		line LogLine
		ts   time.Time
	}
	var parsedLines []parsed
	next := cursor
	add := func(raw, stream string) {
		if raw == "" {
			return
		}
		tsPart, msg, found := strings.Cut(raw, " ")
		ts, perr := time.Parse(time.RFC3339Nano, tsPart)
		if !found || perr != nil {
			parsedLines = append(parsedLines, parsed{line: LogLine{Timestamp: time.Now().UTC(), Stream: stream, Message: truncateLine(raw, 8192)}, ts: time.Now().UTC()})
			return
		}
		if !cursorTime.IsZero() && !ts.After(cursorTime) {
			return
		}
		parsedLines = append(parsedLines, parsed{line: LogLine{Timestamp: ts.UTC(), Stream: stream, Message: truncateLine(msg, 8192)}, ts: ts.UTC()})
	}
	for _, raw := range strings.Split(out, "\n") {
		add(raw, "stdout")
	}
	// Docker writes container stderr to the CLI's stderr; collect it too.
	for _, raw := range strings.Split(errOut, "\n") {
		add(raw, "stderr")
	}
	sort.SliceStable(parsedLines, func(i, j int) bool {
		return parsedLines[i].ts.Before(parsedLines[j].ts)
	})
	var lines []LogLine
	for _, p := range parsedLines {
		lines = append(lines, p.line)
		if !p.ts.IsZero() {
			next = p.ts.Format(time.RFC3339Nano)
		}
	}
	return lines, next, nil
}

func (d *DockerRuntime) Stop(ctx context.Context, h Handle, grace time.Duration) error {
	secs := int(grace.Seconds())
	if secs <= 0 {
		secs = 5
	}
	_, errOut, err := d.run(ctx, d.bin, "stop", "-t", strconv.Itoa(secs), dockerContainerName(h.Allocation))
	if err != nil && !strings.Contains(strings.ToLower(errOut), "no such") {
		return fmt.Errorf("docker runtime: stop: %s", firstLine(strings.TrimSpace(errOut+" "+err.Error())))
	}
	return nil
}

func (d *DockerRuntime) Remove(ctx context.Context, h Handle) error {
	_, errOut, err := d.run(ctx, d.bin, "rm", "-f", dockerContainerName(h.Allocation))
	if err != nil && !strings.Contains(strings.ToLower(errOut), "no such") {
		return fmt.Errorf("docker runtime: remove: %s", firstLine(strings.TrimSpace(errOut+" "+err.Error())))
	}
	return nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
