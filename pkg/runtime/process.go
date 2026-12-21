package runtime

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ProcessRuntime runs workloads as direct child processes in their own process
// group. It is available on every node and is the default runtime for simple
// commands and tests.
type ProcessRuntime struct {
	mu         sync.Mutex
	procs      map[string]*procState
	cpuSamples map[string]procCPUSample
}

type procCPUSample struct {
	ticks uint64
	at    time.Time
}

type procState struct {
	cmd     *exec.Cmd
	handle  Handle
	exited  chan struct{}
	waitErr error
}

type exitRecord struct {
	ExitCode int       `json:"exitCode"`
	At       time.Time `json:"at"`
	Error    string    `json:"error,omitempty"`
}

// NewProcessRuntime creates a process runtime.
func NewProcessRuntime() *ProcessRuntime {
	return &ProcessRuntime{procs: map[string]*procState{}, cpuSamples: map[string]procCPUSample{}}
}

func (p *ProcessRuntime) Name() string { return "process" }

func (p *ProcessRuntime) Probe(ctx context.Context) (bool, string, string) {
	if runtime.GOOS == "windows" {
		return false, "", "the process runtime requires a POSIX operating system"
	}
	return true, runtime.GOOS + "/" + runtime.GOARCH, ""
}

func (p *ProcessRuntime) Start(ctx context.Context, spec Spec) (Handle, error) {
	if len(spec.Command) == 0 {
		return Handle{}, errors.New("process runtime: command is required")
	}
	workDir := spec.WorkDir
	if workDir == "" {
		return Handle{}, errors.New("process runtime: workDir is required")
	}
	logDir := filepath.Join(workDir, "logs")
	if err := os.MkdirAll(logDir, 0o750); err != nil {
		return Handle{}, fmt.Errorf("process runtime: create work dir: %w", err)
	}
	logPath := filepath.Join(logDir, "output.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return Handle{}, fmt.Errorf("process runtime: open log file: %w", err)
	}
	argv := append([]string{}, spec.Command...)
	argv = append(argv, spec.Args...)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = workDir
	cmd.Env = mergedEnv(spec.Env)
	stdoutW := newRedactingWriter(logFile, spec.RedactValues)
	stderrW := newRedactingWriter(logFile, spec.RedactValues)
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	// Start with a fresh timeout context independent of the caller so an HTTP
	// request cancellation cannot kill a workload.
	startCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = startCtx
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return Handle{}, fmt.Errorf("process runtime: start %q: %w", argv[0], err)
	}
	now := time.Now().UTC()
	var startTicks uint64
	if ps, ok := readProcStat(cmd.Process.Pid); ok {
		startTicks = ps.startTicks
	}
	h := Handle{
		Runtime:    p.Name(),
		Allocation: spec.Allocation,
		ID:         strconv.Itoa(cmd.Process.Pid),
		WorkDir:    workDir,
		PID:        cmd.Process.Pid,
		StartTicks: startTicks,
		StartedAt:  now,
		LogFile:    logPath,
	}
	st := &procState{cmd: cmd, handle: h, exited: make(chan struct{})}
	p.mu.Lock()
	p.procs[h.Allocation] = st
	p.mu.Unlock()
	// Remove a stale exit record from a previous attempt.
	_ = os.Remove(filepath.Join(workDir, "exit.json"))
	go func() {
		err := cmd.Wait()
		rec := exitRecord{ExitCode: 0, At: time.Now().UTC()}
		if err != nil {
			rec.ExitCode = 1
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				rec.ExitCode = ee.ExitCode()
				if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
					rec.ExitCode = 128 + int(ws.Signal())
				}
			}
			rec.Error = err.Error()
		}
		if b, mErr := json.Marshal(rec); mErr == nil {
			tmp := filepath.Join(workDir, "exit.json.tmp")
			if os.WriteFile(tmp, b, 0o640) == nil {
				_ = os.Rename(tmp, filepath.Join(workDir, "exit.json"))
			}
		}
		stdoutW.Flush()
		stderrW.Flush()
		_ = logFile.Close()
		p.mu.Lock()
		st.waitErr = err
		p.mu.Unlock()
		close(st.exited)
	}()
	return h, nil
}

func mergedEnv(extra map[string]string) []string {
	env := os.Environ()
	keys := make([]string, 0, len(extra))
	for k := range extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		env = append(env, k+"="+extra[k])
	}
	return env
}

// Inspect returns the state of a process-run allocation. It works for
// processes started by this agent process and for processes adopted from a
// previous agent process (state is read from disk and /proc).
func (p *ProcessRuntime) Inspect(ctx context.Context, h Handle) (State, error) {
	st := State{Phase: "Failed", PID: h.PID, StartedAt: &h.StartedAt}
	if h.PID <= 0 {
		st.Message = "invalid process id"
		st.FailureReason = "StartError"
		return st, nil
	}
	if processAlive(h.PID, h.StartTicks) {
		st.Usage = p.sampleUsage(h.Allocation, h.PID)
	}
	// The process may have just exited; give the background goroutine a
	// moment to persist its exit record before reporting an unknown exit.
	for i := 0; i < 20 && !processAlive(h.PID, h.StartTicks); i++ {
		if rec, ok := readExitRecord(h.WorkDir); ok {
			fin := rec.At
			_ = fin
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if rec, ok := readExitRecord(h.WorkDir); ok {
		fin := rec.At
		st.FinishedAt = &fin
		st.ExitCode = &rec.ExitCode
		st.Phase = "Failed"
		st.FailureReason = "ExitNonZero"
		st.Message = fmt.Sprintf("process exited with code %d", rec.ExitCode)
		if rec.ExitCode == 0 {
			st.Phase = "Succeeded"
			st.FailureReason = ""
			st.Message = "process exited with code 0"
		}
		st.Health = "Unknown"
		return st, nil
	}
	if processAlive(h.PID, h.StartTicks) {
		st.Phase = "Running"
		st.Health = "Healthy"
		st.Message = "process is running"
		return st, nil
	}
	// Process is gone and no exit record is available (for example after an
	// agent crash). The exit code is unknown.
	st.Phase = "Failed"
	st.FailureReason = "ProcessExited"
	st.Message = "process is no longer running and its exit code is unknown"
	st.Health = "Unknown"
	return st, nil
}

func readExitRecord(workDir string) (exitRecord, bool) {
	var rec exitRecord
	if workDir == "" {
		return rec, false
	}
	b, err := os.ReadFile(filepath.Join(workDir, "exit.json"))
	if err != nil {
		return rec, false
	}
	if err := json.Unmarshal(b, &rec); err != nil {
		return rec, false
	}
	return rec, true
}

func (p *ProcessRuntime) Stop(ctx context.Context, h Handle, grace time.Duration) error {
	if h.PID <= 0 {
		return nil
	}
	if grace <= 0 {
		grace = 5 * time.Second
	}
	// Only signal the process if it is alive and started at the recorded
	// time, which protects against PID reuse.
	p.mu.Lock()
	ps := p.procs[h.Allocation]
	p.mu.Unlock()
	if ps != nil {
		select {
		case <-ps.exited:
			return nil
		default:
		}
	}
	if !processAlive(h.PID, h.StartTicks) {
		return nil
	}
	_ = syscall.Kill(-h.PID, syscall.SIGTERM)
	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		if ps != nil {
			select {
			case <-ps.exited:
				return nil
			default:
			}
		} else if !processAlive(h.PID, h.StartTicks) {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	_ = syscall.Kill(-h.PID, syscall.SIGKILL)
	// Give the kernel a moment to tear the process down.
	for i := 0; i < 20; i++ {
		if !processAlive(h.PID, h.StartTicks) {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}

// sampleUsage returns current CPU millicores (rate between successive
// samples) and resident memory for a process.
func (p *ProcessRuntime) sampleUsage(allocation string, pid int) Usage {
	u := Usage{MemoryUsedBytes: readRSSBytes(pid), ProcessCount: 1}
	ps, ok := readProcStat(pid)
	if !ok {
		return u
	}
	now := time.Now()
	p.mu.Lock()
	prev, seen := p.cpuSamples[allocation]
	p.cpuSamples[allocation] = procCPUSample{ticks: ps.cpuTicks, at: now}
	p.mu.Unlock()
	if seen {
		u.CPUUsedMilli = cpuUsage(prev.ticks, prev.at, ps.cpuTicks, now)
	}
	return u
}

func (p *ProcessRuntime) Remove(ctx context.Context, h Handle) error {
	_ = p.Stop(ctx, h, 2*time.Second)
	p.mu.Lock()
	delete(p.procs, h.Allocation)
	delete(p.cpuSamples, h.Allocation)
	p.mu.Unlock()
	if h.WorkDir != "" {
		// Keep the log file long enough for the agent to ship final lines;
		// the agent removes the whole work dir after shipping logs.
		return os.Remove(filepath.Join(h.WorkDir, "exit.json"))
	}
	return nil
}

// Logs reads new lines from the allocation log file starting at the byte
// offset stored in cursor.
func (p *ProcessRuntime) Logs(ctx context.Context, h Handle, cursor string) ([]LogLine, string, error) {
	if h.LogFile == "" {
		return nil, cursor, nil
	}
	offset := int64(0)
	if cursor != "" {
		if n, err := strconv.ParseInt(cursor, 10, 64); err == nil && n >= 0 {
			offset = n
		}
	}
	f, err := os.Open(h.LogFile)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, cursor, nil
		}
		return nil, cursor, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, cursor, err
	}
	if fi.Size() < offset {
		// Log file was truncated; start again from zero.
		offset = 0
	}
	if fi.Size() == offset {
		return nil, cursor, nil
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, cursor, err
	}
	// Cap one read to 256 KiB so a noisy workload cannot stall the agent.
	const maxRead = 256 * 1024
	limited := io.LimitReader(f, maxRead)
	br := bufio.NewReader(limited)
	var lines []LogLine
	var consumed int64
	now := time.Now().UTC()
	for {
		line, err := br.ReadString('\n')
		if len(line) > 0 {
			if !strings.HasSuffix(line, "\n") {
				// Partial trailing line: wait for the newline in a later read.
				if err == io.EOF && consumed+int64(len(line)) < fi.Size()-offset {
					break
				}
				if err == io.EOF {
					break
				}
			}
			text := strings.TrimRight(line, "\r\n")
			lines = append(lines, LogLine{Timestamp: now, Stream: "combined", Message: truncateLine(text, 8192)})
			consumed += int64(len(line))
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return lines, strconv.FormatInt(offset+consumed, 10), err
		}
	}
	return lines, strconv.FormatInt(offset+consumed, 10), nil
}

func truncateLine(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…(truncated)"
}

// redactingWriter wraps an io.Writer and replaces secret values with a
// placeholder. Complete lines are flushed as soon as a newline is seen so
// that log readers do not stall; any trailing partial line is flushed on
// Flush.
type redactingWriter struct {
	dst    io.Writer
	values []string
	buf    []byte
}

func newRedactingWriter(dst io.Writer, values []string) *redactingWriter {
	return &redactingWriter{dst: dst, values: values}
}

func (w *redactingWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		idx := -1
		for i, b := range w.buf {
			if b == '\n' {
				idx = i
				break
			}
		}
		if idx < 0 {
			break
		}
		line := w.buf[:idx+1]
		w.buf = w.buf[idx+1:]
		if _, err := w.dst.Write([]byte(redactLine(string(line), w.values))); err != nil {
			return len(p), err
		}
	}
	return len(p), nil
}

func (w *redactingWriter) Flush() {
	if len(w.buf) == 0 {
		return
	}
	_, _ = w.dst.Write([]byte(redactLine(string(w.buf), w.values)))
	w.buf = nil
}

func redactLine(s string, values []string) string {
	for _, v := range values {
		if v == "" {
			continue
		}
		s = strings.ReplaceAll(s, v, "[REDACTED]")
	}
	return s
}
