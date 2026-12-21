// Package agent implements the Bowline node agent. The agent registers the
// node, sends heartbeats with real resource usage, runs the allocations the
// control plane assigns, ships logs, reports lifecycle state and adopts its
// workloads again after an agent restart.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/pkg/runtime"
	"github.com/Mujtaba2598/Bowline/pkg/sdk"
	"github.com/Mujtaba2598/Bowline/pkg/version"
)

// Config configures the agent.
type Config struct {
	Server            string
	JoinToken         string
	Name              string
	Cluster           string
	Labels            map[string]string
	DataDir           string
	Runtimes          []string
	HeartbeatInterval time.Duration
	PollInterval      time.Duration
	HTTPClient        *http.Client
	Logger            *slog.Logger
}

// Agent is a node agent.
type Agent struct {
	cfg         Config
	client      *sdk.AgentClient
	logger      *slog.Logger
	runtimes    map[string]runtime.Runtime
	rtOrder     []string
	system      v1.SystemInfo
	capacity    v1.ResourceList
	allocatable v1.ResourceList

	managed           map[string]*managedAlloc
	prevCPU           cpuSample
	registered        bool
	lastProbe         time.Time
	lastProbeRuntimes []v1.RuntimeInfo
}

type managedAlloc struct {
	key          string
	ns           string
	name         string
	workload     string
	restartCount int32
	healthCheck  *v1.HealthCheck
	secretValues []string
	handle       runtime.Handle
	cursor       string
	state        runtime.State
	phase        string // reported phase
	lastReport   time.Time
	reported     bool
	done         bool
	healthFails  int
	nextHealth   time.Time
	usage        runtime.Usage
}

type persistedState struct {
	Key          string         `json:"key"`
	Namespace    string         `json:"namespace"`
	Name         string         `json:"name"`
	Workload     string         `json:"workload"`
	RestartCount int32          `json:"restartCount"`
	Handle       runtime.Handle `json:"handle"`
	Cursor       string         `json:"cursor"`
	Phase        string         `json:"phase"`
	SavedAt      time.Time      `json:"savedAt"`
}

type savedCredential struct {
	Server     string `json:"server"`
	Node       string `json:"node"`
	Credential string `json:"credential"`
	Cluster    string `json:"cluster"`
}

// New creates an agent, probes runtimes and discovers node resources.
func New(cfg Config) (*Agent, error) {
	if cfg.Server == "" {
		return nil, errors.New("agent: server URL is required")
	}
	if cfg.Name == "" {
		return nil, errors.New("agent: node name is required")
	}
	if cfg.DataDir == "" {
		cfg.DataDir = "./.bowline-agent"
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 2 * time.Second
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 400 * time.Millisecond
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "state"), 0o750); err != nil {
		return nil, fmt.Errorf("agent: create data dir: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "workloads"), 0o750); err != nil {
		return nil, fmt.Errorf("agent: create data dir: %w", err)
	}
	cl, err := sdk.NewAgentClient(sdk.AgentConfig{Server: cfg.Server, JoinToken: cfg.JoinToken, Node: cfg.Name, HTTPClient: cfg.HTTPClient})
	if err != nil {
		return nil, err
	}
	a := &Agent{
		cfg: cfg, client: cl, logger: logger,
		runtimes: map[string]runtime.Runtime{},
		managed:  map[string]*managedAlloc{},
	}
	// Runtimes to probe.
	wanted := cfg.Runtimes
	if len(wanted) == 0 {
		wanted = []string{v1.RuntimeProcess, v1.RuntimeDocker}
	}
	for _, name := range wanted {
		switch name {
		case v1.RuntimeProcess:
			if _, dup := a.runtimes[name]; !dup {
				a.runtimes[name] = runtime.NewProcessRuntime()
				a.rtOrder = append(a.rtOrder, name)
			}
		case v1.RuntimeDocker:
			if _, dup := a.runtimes[name]; !dup {
				a.runtimes[name] = runtime.NewDockerRuntime()
				a.rtOrder = append(a.rtOrder, name)
			}
		default:
			return nil, fmt.Errorf("agent: unknown runtime %q (supported: process, docker)", name)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	a.probeRuntimes(ctx)
	a.discoverResources()
	// Load a saved node credential if it exists and matches this server/name.
	if saved, ok := a.loadCredential(); ok && saved.Server == strings.TrimRight(cfg.Server, "/") && saved.Node == cfg.Name {
		cl.SetCredential(saved.Node, saved.Credential)
	}
	return a, nil
}

// NodeName returns the node name.
func (a *Agent) NodeName() string { return a.cfg.Name }

func (a *Agent) probeRuntimes(ctx context.Context) {
	infos := make([]v1.RuntimeInfo, 0, len(a.rtOrder))
	for _, name := range a.rtOrder {
		rt := a.runtimes[name]
		pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		ok, ver, msg := rt.Probe(pctx)
		cancel()
		infos = append(infos, v1.RuntimeInfo{Name: name, Version: ver, Available: ok, Message: msg})
	}
	a.lastProbeRuntimes = infos
	a.lastProbe = time.Now()
}

func (a *Agent) runtimeInfos() []v1.RuntimeInfo {
	return append([]v1.RuntimeInfo(nil), a.lastProbeRuntimes...)
}

// discoverResources detects CPU, memory and GPU capacity from the host.
func (a *Agent) discoverResources() {
	host, _ := os.Hostname()
	cpuCount := 0
	cpuModel := ""
	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "processor") {
				cpuCount++
			}
			if strings.HasPrefix(line, "model name") && cpuModel == "" {
				if _, v, ok := strings.Cut(line, ":"); ok {
					cpuModel = strings.TrimSpace(v)
				}
			}
		}
	}
	if cpuCount == 0 {
		cpuCount = numCPU()
	}
	if cpuCount <= 0 {
		cpuCount = 1
	}
	totalMem := readTotalMemory()
	if totalMem <= 0 {
		totalMem = 2 << 30
	}
	gpuCount, gpuVendor := detectGPUs()
	kernel := ""
	if b, err := os.ReadFile("/proc/sys/kernel/osrelease"); err == nil {
		kernel = strings.TrimSpace(string(b))
	}
	a.system = v1.SystemInfo{
		OS: goos(), Arch: goarch(), KernelVersion: kernel, Hostname: host, CPUModel: cpuModel,
		CPUCount: cpuCount, TotalMemoryBytes: totalMem, GPUCount: gpuCount, GPUVendor: gpuVendor,
		AgentVersion: version.Version,
	}
	a.capacity = v1.ResourceList{CPU: int64(cpuCount) * 1000, Memory: totalMem, GPU: int64(gpuCount)}
	// Reserve headroom for the operating system and the agent itself.
	a.allocatable = v1.ResourceList{
		CPU:    a.capacity.CPU * 95 / 100,
		Memory: a.capacity.Memory * 90 / 100,
		GPU:    a.capacity.GPU,
	}
}

func detectGPUs() (int, string) {
	path, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return 0, ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--query-gpu=name", "--format=csv,noheader").Output()
	if err != nil {
		return 0, ""
	}
	lines := 0
	for _, l := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(l) != "" {
			lines++
		}
	}
	if lines > 0 {
		return lines, "NVIDIA"
	}
	return 0, ""
}

func (a *Agent) credentialPath() string { return filepath.Join(a.cfg.DataDir, "credential.json") }

func (a *Agent) loadCredential() (savedCredential, bool) {
	var c savedCredential
	b, err := os.ReadFile(a.credentialPath())
	if err != nil {
		return c, false
	}
	if err := json.Unmarshal(b, &c); err != nil || c.Credential == "" {
		return c, false
	}
	return c, true
}

func (a *Agent) saveCredential(node, credential, cluster string) {
	c := savedCredential{Server: strings.TrimRight(a.cfg.Server, "/"), Node: node, Credential: credential, Cluster: cluster}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(a.credentialPath(), b, 0o600)
}

func (a *Agent) register(ctx context.Context) error {
	req := sdk.RegisterRequest{
		Name: a.cfg.Name, Cluster: a.cfg.Cluster, Labels: a.cfg.Labels,
		System: a.system, Runtimes: a.runtimeInfos(), Capacity: a.capacity, Allocatable: a.allocatable,
	}
	resp, err := a.client.Register(ctx, req)
	if err != nil {
		return err
	}
	a.saveCredential(resp.Node, resp.Credential, resp.Cluster)
	a.registered = true
	if resp.HeartbeatIntervalSeconds > 0 && resp.HeartbeatIntervalSeconds >= 1 {
		a.cfg.HeartbeatInterval = time.Duration(resp.HeartbeatIntervalSeconds) * time.Second
	}
	a.logger.Info("node registered", "node", resp.Node, "cluster", resp.Cluster)
	return nil
}

// Run runs the agent until ctx is cancelled. On shutdown it leaves workloads
// running and saves their state so a restarted agent can adopt them. The
// control plane decides whether orphaned workloads are restarted elsewhere
// when heartbeats stop.
func (a *Agent) Run(ctx context.Context) error {
	a.loadPersisted()
	if err := a.ensureRegistered(ctx); err != nil {
		return err
	}
	beat := time.NewTicker(a.cfg.HeartbeatInterval)
	defer beat.Stop()
	poll := time.NewTicker(a.cfg.PollInterval)
	defer poll.Stop()
	// First heartbeat immediately reconciles desired state.
	_ = a.heartbeat(ctx)
	for {
		select {
		case <-ctx.Done():
			a.saveAllStates()
			a.logger.Info("agent stopping; leaving workloads running for adoption", "managed", len(a.managed))
			return nil
		case <-beat.C:
			if err := a.heartbeat(ctx); err != nil && ctx.Err() == nil {
				a.logger.Warn("heartbeat failed", "error", err)
			}
		case <-poll.C:
			a.pollManaged(ctx)
			if time.Since(a.lastProbe) > 30*time.Second && ctx.Err() == nil {
				pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				a.probeRuntimes(pctx)
				cancel()
			}
		}
	}
}

func (a *Agent) ensureRegistered(ctx context.Context) error {
	// If we have a credential, check it with a heartbeat.
	if _, ok := a.loadCredential(); ok {
		hctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		_, err := a.client.Heartbeat(hctx, a.heartbeatRequest())
		cancel()
		if err == nil {
			a.registered = true
			a.logger.Info("reconnected with existing node credential", "node", a.cfg.Name)
			return nil
		}
		if !errors.Is(err, sdk.ErrNodeNotFound) {
			a.logger.Warn("credential check failed; registering with join token", "error", err)
		}
	}
	if a.cfg.JoinToken == "" {
		return errors.New("agent: no saved credential and no join token; pass --token")
	}
	backoff := 500 * time.Millisecond
	for attempt := 0; attempt < 20; attempt++ {
		rctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := a.register(rctx)
		cancel()
		if err == nil {
			return nil
		}
		var apiErr *sdk.APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized {
			return fmt.Errorf("agent registration rejected: %w", err)
		}
		a.logger.Warn("registration failed; retrying", "attempt", attempt+1, "error", err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		if backoff < 5*time.Second {
			backoff *= 2
		}
	}
	return errors.New("agent: registration did not succeed after retries")
}

func (a *Agent) heartbeatRequest() sdk.HeartbeatRequest {
	usage := a.nodeUsage()
	return sdk.HeartbeatRequest{
		System: &a.system, Runtimes: a.runtimeInfos(), Capacity: &a.capacity, Allocatable: &a.allocatable,
		Usage: usage, AgentTime: time.Now().UTC(), AgentVersion: version.Version,
	}
}

// nodeUsage measures host CPU and memory usage from /proc (or falls back to
// the sum of managed allocation usage).
func (a *Agent) nodeUsage() v1.NodeUsage {
	if cpuPct, ok := sampleCPU(&a.prevCPU); ok {
		usedBytes, memOK := readUsedMemory()
		if !memOK {
			usedBytes = a.allocUsage().MemoryUsedBytes
		}
		return v1.NodeUsage{
			CPUUsedMilli:    int64(float64(a.capacity.CPU) * cpuPct / 100),
			MemoryUsedBytes: usedBytes,
			CPUPercent:      cpuPct,
			MemoryPercent:   percentOf(usedBytes, a.capacity.Memory),
		}
	}
	sum := a.allocUsage()
	return v1.NodeUsage{
		CPUUsedMilli: sum.CPUUsedMilli, MemoryUsedBytes: sum.MemoryUsedBytes,
		CPUPercent: percentOf(sum.CPUUsedMilli, a.capacity.CPU), MemoryPercent: percentOf(sum.MemoryUsedBytes, a.capacity.Memory),
	}
}

func percentOf(part, total int64) float64 {
	if total <= 0 {
		return 0
	}
	p := 100 * float64(part) / float64(total)
	if p < 0 {
		p = 0
	}
	if p > 100 {
		p = 100
	}
	return p
}

func (a *Agent) allocUsage() runtime.Usage {
	var sum runtime.Usage
	for _, m := range a.managed {
		sum.CPUUsedMilli += m.usage.CPUUsedMilli
		sum.MemoryUsedBytes += m.usage.MemoryUsedBytes
	}
	return sum
}

func (a *Agent) heartbeat(ctx context.Context) error {
	hctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	resp, err := a.client.Heartbeat(hctx, a.heartbeatRequest())
	if errors.Is(err, sdk.ErrNodeNotFound) {
		a.logger.Warn("node is not registered on the server; registering again")
		if rerr := a.register(hctx); rerr != nil {
			return rerr
		}
		resp, err = a.client.Heartbeat(hctx, a.heartbeatRequest())
	}
	if err != nil {
		return err
	}
	if resp.HeartbeatIntervalSeconds > 0 {
		d := time.Duration(resp.HeartbeatIntervalSeconds) * time.Second
		if d >= time.Second && d != a.cfg.HeartbeatInterval && d <= 30*time.Second {
			a.cfg.HeartbeatInterval = d
		}
	}
	a.reconcileDesired(ctx, resp.Allocations)
	return nil
}

func keyOf(ns, name string) string { return ns + "/" + name }

func (a *Agent) workDir(ns, name string) string {
	return filepath.Join(a.cfg.DataDir, "workloads", ns, name)
}

func (a *Agent) statePath(ns, name string) string {
	return filepath.Join(a.cfg.DataDir, "state", ns, name+".json")
}

func (a *Agent) saveState(m *managedAlloc) {
	st := persistedState{Key: m.key, Namespace: m.ns, Name: m.name, Workload: m.workload, RestartCount: m.restartCount, Handle: m.handle, Cursor: m.cursor, Phase: m.phase, SavedAt: time.Now().UTC()}
	b, err := json.Marshal(st)
	if err != nil {
		return
	}
	path := a.statePath(m.ns, m.name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o640); err == nil {
		_ = os.Rename(tmp, path)
	}
}

func (a *Agent) deleteState(ns, name string) {
	_ = os.Remove(a.statePath(ns, name))
}

func (a *Agent) saveAllStates() {
	for _, m := range a.managed {
		if !m.done {
			a.saveState(m)
		}
	}
}

// loadPersisted loads saved handles from a previous agent run. They are
// adopted if the server still assigns them, and stopped otherwise.
func (a *Agent) loadPersisted() {
	root := filepath.Join(a.cfg.DataDir, "state")
	count := 0
	_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".json") {
			return nil
		}
		b, rerr := os.ReadFile(path)
		if rerr != nil {
			return nil
		}
		var st persistedState
		if json.Unmarshal(b, &st) != nil || st.Handle.Allocation == "" || st.Namespace == "" {
			return nil
		}
		m := &managedAlloc{
			key: st.Key, ns: st.Namespace, name: st.Name, workload: st.Workload, restartCount: st.RestartCount,
			handle: st.Handle, cursor: st.Cursor, phase: st.Phase,
		}
		a.managed[m.key] = m
		count++
		return nil
	})
	if count > 0 {
		a.logger.Info("loaded workload handles from a previous run for adoption", "count", count)
	}
}

func (a *Agent) reconcileDesired(ctx context.Context, desired []*v1.Allocation) {
	want := map[string]*v1.Allocation{}
	for _, d := range desired {
		want[keyOf(d.Metadata.Namespace, d.Metadata.Name)] = d
	}
	for key, m := range a.managed {
		d, ok := want[key]
		if !ok {
			a.removeManaged(ctx, m, "allocation is no longer assigned to this node")
			continue
		}
		if m.secretValues == nil && len(d.Spec.SecretEnv) > 0 {
			m.secretValues = a.resolveSecretValues(ctx, d)
		}
		if m.secretValues == nil {
			m.secretValues = []string{}
		}
		if m.restartCount != d.Spec.RestartCount {
			// The allocation restarted for a new attempt.
			a.removeManaged(ctx, m, "allocation restarted with a new attempt")
			delete(a.managed, key)
		}
	}
	for key, d := range want {
		if _, ok := a.managed[key]; ok {
			continue
		}
		a.startAllocation(ctx, d)
	}
}

// resolveSecretValues fetches the secret values referenced by an allocation so
// they can be redacted from shipped logs. Failures are ignored; redaction is
// best-effort.
func (a *Agent) resolveSecretValues(ctx context.Context, d *v1.Allocation) []string {
	values := []string{}
	cache := map[string]map[string]string{}
	for _, ref := range d.Spec.SecretEnv {
		ns := ref.Namespace
		if ns == "" {
			ns = d.Metadata.Namespace
		}
		key := ns + "/" + ref.Secret
		data, ok := cache[key]
		if !ok {
			fetched, err := a.client.GetSecretData(ctx, ns, ref.Secret)
			if err != nil {
				continue
			}
			data = fetched
			cache[key] = data
		}
		if v, ok := data[ref.Key]; ok && v != "" {
			values = append(values, v)
		}
	}
	return values
}

// redactSecrets replaces any occurrence of a secret value with a placeholder.
func redactSecrets(s string, values []string) string {
	for _, v := range values {
		if v == "" {
			continue
		}
		s = strings.ReplaceAll(s, v, "[REDACTED]")
	}
	return s
}

func (a *Agent) startAllocation(ctx context.Context, d *v1.Allocation) {
	ns, name := d.Metadata.Namespace, d.Metadata.Name
	key := keyOf(ns, name)
	rt := a.runtimes[d.Spec.Runtime]
	if rt == nil {
		a.reportStartFailure(ctx, d, fmt.Sprintf("runtime %q is not configured on this node", d.Spec.Runtime))
		return
	}
	available := false
	for _, info := range a.lastProbeRuntimes {
		if info.Name == d.Spec.Runtime && info.Available {
			available = true
		}
	}
	if !available {
		a.reportStartFailure(ctx, d, fmt.Sprintf("runtime %q is not available on this node", d.Spec.Runtime))
		return
	}
	workDir := a.workDir(ns, name)
	// A fresh directory per attempt keeps logs and exit records separate.
	_ = os.RemoveAll(workDir)
	if err := os.MkdirAll(workDir, 0o750); err != nil {
		a.reportStartFailure(ctx, d, "could not create workload directory: "+err.Error())
		return
	}
	// Resolve secret references into environment variables. Values are fetched
	// from the control plane and never persisted in the allocation spec.
	env := make(map[string]string, len(d.Spec.Env))
	for k, v := range d.Spec.Env {
		env[k] = v
	}
	secretEnv := map[string]string{}
	secretCache := map[string]map[string]string{}
	secretValues := []string{}
	for envName, ref := range d.Spec.SecretEnv {
		ns := ref.Namespace
		if ns == "" {
			ns = d.Metadata.Namespace
		}
		key := ns + "/" + ref.Secret
		data, ok := secretCache[key]
		if !ok {
			fetched, err := a.client.GetSecretData(ctx, ns, ref.Secret)
			if err != nil {
				a.reportStartFailure(ctx, d, "could not read secret "+ref.Secret+": "+err.Error())
				return
			}
			data = fetched
			secretCache[key] = data
		}
		value, ok := data[ref.Key]
		if !ok {
			a.reportStartFailure(ctx, d, "secret "+ref.Secret+" has no key "+ref.Key)
			return
		}
		secretEnv[envName] = value
		if value != "" {
			secretValues = append(secretValues, value)
		}
	}
	envFile := ""
	if len(secretEnv) > 0 {
		envFile = filepath.Join(workDir, "secrets.env")
		var b strings.Builder
		keys := make([]string, 0, len(secretEnv))
		for k := range secretEnv {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteString(k + "=" + secretEnv[k] + "\n")
		}
		if err := os.WriteFile(envFile, []byte(b.String()), 0o600); err != nil {
			a.reportStartFailure(ctx, d, "could not write secret env file: "+err.Error())
			return
		}
	}
	spec := runtime.Spec{
		Namespace: ns, Workload: d.Spec.Workload, Allocation: name, Image: d.Spec.Image,
		Command: d.Spec.Command, Args: d.Spec.Args, Env: env, EnvFile: envFile, RedactValues: secretValues,
		CPULimitMilli: d.Spec.Resources.Limits.CPU, MemoryLimitBytes: d.Spec.Resources.Limits.Memory,
		WorkDir: workDir,
	}
	sctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	handle, err := rt.Start(sctx, spec)
	if envFile != "" {
		_ = os.Remove(envFile)
	}
	if err != nil {
		a.reportStartFailure(ctx, d, err.Error())
		return
	}
	m := &managedAlloc{
		key: key, ns: ns, name: name, workload: d.Spec.Workload, restartCount: d.Spec.RestartCount,
		healthCheck: d.Spec.HealthCheck, handle: handle, phase: v1.AllocScheduled, secretValues: secretValues,
	}
	a.managed[key] = m
	a.saveState(m)
	a.logger.Info("allocation started", "allocation", name, "workload", d.Spec.Workload, "runtime", d.Spec.Runtime, "pid", handle.PID)
}

// reportStartFailure reports a Failed status when the runtime cannot start the
// allocation. The allocation controller applies the restart policy and backoff.
func (a *Agent) reportStartFailure(ctx context.Context, d *v1.Allocation, message string) {
	rctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := a.client.ReportStatus(rctx, d.Metadata.Namespace, d.Metadata.Name, sdk.AllocationStatusRequest{
		Phase: v1.AllocFailed, Message: message, FailureReason: "StartError", Health: "Unknown", Usage: v1.AllocationUsage{},
	})
	if err != nil && !errors.Is(err, sdk.ErrAllocationGone) {
		a.logger.Warn("failed to report start failure", "allocation", d.Metadata.Name, "error", err)
	}
	a.logger.Warn("allocation failed to start", "allocation", d.Metadata.Name, "error", message)
	// Track the failed attempt so it is not started repeatedly until the
	// controller issues a new attempt.
	a.managed[keyOf(d.Metadata.Namespace, d.Metadata.Name)] = &managedAlloc{
		key: keyOf(d.Metadata.Namespace, d.Metadata.Name), ns: d.Metadata.Namespace, name: d.Metadata.Name,
		workload: d.Spec.Workload, restartCount: d.Spec.RestartCount, phase: v1.AllocFailed, done: true, reported: true,
	}
}

func (a *Agent) removeManaged(ctx context.Context, m *managedAlloc, reason string) {
	a.logger.Info("stopping workload instance", "allocation", m.name, "reason", reason)
	if m.handle.Allocation != "" {
		rctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if rt := a.runtimes[m.handle.Runtime]; rt != nil {
			if err := rt.Stop(rctx, m.handle, 5*time.Second); err != nil {
				a.logger.Warn("stop failed", "allocation", m.name, "error", err)
			}
			if err := rt.Remove(rctx, m.handle); err != nil {
				a.logger.Warn("remove failed", "allocation", m.name, "error", err)
			}
		}
		cancel()
	}
	_ = os.RemoveAll(a.workDir(m.ns, m.name))
	a.deleteState(m.ns, m.name)
	delete(a.managed, m.key)
}

func (a *Agent) pollManaged(ctx context.Context) {
	keys := make([]string, 0, len(a.managed))
	for k := range a.managed {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		m := a.managed[key]
		if m == nil || m.done {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		rt := a.runtimes[m.handle.Runtime]
		if rt == nil {
			continue
		}
		ictx, cancel := context.WithTimeout(ctx, 10*time.Second)
		st, err := rt.Inspect(ictx, m.handle)
		cancel()
		if err != nil {
			a.logger.Warn("inspect failed", "allocation", m.name, "error", err)
			continue
		}
		m.state = st
		m.usage = st.Usage

		// Ship logs on every poll.
		if gone := a.shipLogs(ctx, m, rt, false); gone {
			a.removeManaged(ctx, m, "allocation no longer exists on the server")
			continue
		}

		switch st.Phase {
		case "Running":
			// HTTP health checks.
			if m.healthCheck != nil && m.healthCheck.Type == "http" {
				if time.Now().After(m.nextHealth) {
					interval := time.Duration(m.healthCheck.IntervalSeconds) * time.Second
					if interval <= 0 {
						interval = 10 * time.Second
					}
					m.nextHealth = time.Now().Add(interval)
					if err := httpHealthCheck(ctx, m.healthCheck); err != nil {
						m.healthFails++
						a.logger.Warn("health check failed", "allocation", m.name, "failures", m.healthFails, "error", err)
						threshold := m.healthCheck.FailureThreshold
						if threshold <= 0 {
							threshold = 3
						}
						if m.healthFails >= threshold {
							sctx, scancel := context.WithTimeout(context.Background(), 15*time.Second)
							_ = rt.Stop(sctx, m.handle, 5*time.Second)
							scancel()
							ic := 137
							_ = a.client.ReportStatus(ctx, m.ns, m.name, sdk.AllocationStatusRequest{
								Phase: v1.AllocFailed, Message: fmt.Sprintf("HTTP health check failed %d times: %v", m.healthFails, err),
								FailureReason: "HealthCheckFailed", ExitCode: &ic, Health: "Unhealthy", PID: m.handle.PID, ContainerID: m.handle.ContainerID,
								Usage: a.usageOf(st.Usage), StartedAt: st.StartedAt,
							})
							_ = os.RemoveAll(a.workDir(m.ns, m.name))
							a.deleteState(m.ns, m.name)
							m.done = true
							m.phase = v1.AllocFailed
							continue
						}
					} else {
						m.healthFails = 0
					}
				}
			}
			if m.phase != v1.AllocRunning || time.Since(m.lastReport) >= 5*time.Second || !m.reported {
				if a.reportStatus(ctx, m, v1.AllocRunning, st) {
					m.phase = v1.AllocRunning
					m.reported = true
					m.lastReport = time.Now()
					a.saveState(m)
				}
			}
		case "Failed", "Succeeded":
			// Ship final logs, then report the terminal state once.
			if gone := a.shipLogs(ctx, m, rt, true); gone {
				a.removeManaged(ctx, m, "allocation no longer exists on the server")
				continue
			}
			phase := v1.AllocFailed
			if st.Phase == "Succeeded" {
				phase = v1.AllocSucceeded
			}
			if a.reportStatus(ctx, m, phase, st) {
				a.logger.Info("allocation finished", "allocation", m.name, "phase", phase, "reason", st.FailureReason, "exitCode", st.ExitCode)
				m.phase = phase
				m.done = true
				m.reported = true
				_ = rt.Remove(ctx, m.handle)
				_ = os.RemoveAll(a.workDir(m.ns, m.name))
				a.deleteState(m.ns, m.name)
			}
		}
	}
}

func (a *Agent) usageOf(u runtime.Usage) v1.AllocationUsage {
	return v1.AllocationUsage{CPUUsedMilli: u.CPUUsedMilli, MemoryUsedBytes: u.MemoryUsedBytes, ProcessCount: u.ProcessCount}
}

// reportStatus sends the current state. It returns true when the server
// accepted it. If the allocation no longer exists it returns false and the
// caller drops the instance.
func (a *Agent) reportStatus(ctx context.Context, m *managedAlloc, phase string, st runtime.State) bool {
	req := sdk.AllocationStatusRequest{
		Phase: phase, Message: st.Message, PID: st.PID, ContainerID: st.ContainerID,
		ExitCode: st.ExitCode, FailureReason: st.FailureReason, Health: st.Health,
		Usage: a.usageOf(st.Usage), StartedAt: st.StartedAt, FinishedAt: st.FinishedAt,
	}
	if m.handle.PID > 0 && req.PID == 0 {
		req.PID = m.handle.PID
	}
	if m.handle.ContainerID != "" && req.ContainerID == "" {
		req.ContainerID = m.handle.ContainerID
	}
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err := a.client.ReportStatus(rctx, m.ns, m.name, req)
	if err == nil {
		return true
	}
	if errors.Is(err, sdk.ErrAllocationGone) {
		a.logger.Info("server no longer tracks allocation; stopping it", "allocation", m.name)
		a.removeManaged(ctx, m, "allocation removed on the server")
		return false
	}
	a.logger.Warn("status report failed", "allocation", m.name, "error", err)
	return false
}

// shipLogs reads new log lines from the runtime and sends them. It returns
// true when the allocation no longer exists on the server.
func (a *Agent) shipLogs(ctx context.Context, m *managedAlloc, rt runtime.Runtime, final bool) bool {
	for i := 0; i < 40; i++ {
		lctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		lines, next, err := rt.Logs(lctx, m.handle, m.cursor)
		cancel()
		if err != nil {
			a.logger.Warn("log read failed", "allocation", m.name, "error", err)
			return false
		}
		if len(lines) == 0 {
			if next != m.cursor {
				m.cursor = next
			}
			return false
		}
		inputs := make([]sdk.LogLineInput, 0, len(lines))
		for _, l := range lines {
			inputs = append(inputs, sdk.LogLineInput{Timestamp: l.Timestamp, Stream: l.Stream, Message: redactSecrets(l.Message, m.secretValues)})
		}
		sctx, scancel := context.WithTimeout(ctx, 15*time.Second)
		err = a.client.ShipLogs(sctx, m.ns, m.name, inputs)
		scancel()
		if err != nil {
			if errors.Is(err, sdk.ErrAllocationGone) {
				return true
			}
			a.logger.Warn("log shipping failed", "allocation", m.name, "error", err)
			return false
		}
		m.cursor = next
		if !final && len(lines) < 100 {
			return false
		}
		if len(lines) < 100 {
			return false
		}
	}
	return false
}

func httpHealthCheck(ctx context.Context, hc *v1.HealthCheck) error {
	timeout := time.Duration(hc.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	path := hc.HTTPPath
	if path == "" {
		path = "/"
	}
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, "http://127.0.0.1:"+strconv.Itoa(hc.Port)+path, nil)
	if err != nil {
		return err
	}
	client := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return errors.New("redirects are not allowed for health checks")
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		return nil
	}
	return fmt.Errorf("health endpoint returned HTTP %d", resp.StatusCode)
}
