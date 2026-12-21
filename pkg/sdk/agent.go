package sdk

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

// ErrAllocationGone is returned when an allocation no longer exists on the
// server and the agent must drop it.
var ErrAllocationGone = errors.New("allocation no longer exists")

// ErrNodeNotFound is returned when the server does not know this node; the
// agent must register again.
var ErrNodeNotFound = errors.New("node is not registered")

// AgentConfig configures the agent client.
type AgentConfig struct {
	Server     string
	JoinToken  string
	Node       string
	Credential string
	HTTPClient *http.Client
}

// AgentClient talks to the Bowline API as a node agent.
type AgentClient struct {
	base       string
	node       string
	credential string
	joinToken  string
	hc         *http.Client
}

// NewAgentClient creates an agent client.
func NewAgentClient(cfg AgentConfig) (*AgentClient, error) {
	if strings.TrimSpace(cfg.Server) == "" {
		return nil, errors.New("sdk: server URL is required")
	}
	u, err := url.Parse(cfg.Server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("sdk: invalid server URL %q", cfg.Server)
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	return &AgentClient{
		base: strings.TrimRight(cfg.Server, "/"), node: cfg.Node, credential: cfg.Credential, joinToken: cfg.JoinToken, hc: hc,
	}, nil
}

// SetCredential sets the node credential obtained from registration.
func (a *AgentClient) SetCredential(node, credential string) {
	a.node = node
	a.credential = credential
	a.joinToken = ""
}

func (a *AgentClient) do(ctx context.Context, method, path string, body any, out any, agentAuth bool) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "bowline-agent")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if agentAuth {
		req.Header.Set("X-Bowline-Node", a.node)
		req.Header.Set("Authorization", "Bearer "+a.credential)
	}
	resp, err := a.hc.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return decodeAPIError(resp.StatusCode, data)
	}
	if out == nil || resp.StatusCode == http.StatusNoContent {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

// RegisterRequest registers a node.
type RegisterRequest struct {
	JoinToken   string            `json:"joinToken"`
	Name        string            `json:"name"`
	Cluster     string            `json:"cluster,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	System      v1.SystemInfo     `json:"system"`
	Runtimes    []v1.RuntimeInfo  `json:"runtimes"`
	Capacity    v1.ResourceList   `json:"capacity"`
	Allocatable v1.ResourceList   `json:"allocatable,omitempty"`
}

// RegisterResponse is returned by Register.
type RegisterResponse struct {
	Node                     string `json:"node"`
	Credential               string `json:"credential"`
	Cluster                  string `json:"cluster"`
	HeartbeatIntervalSeconds int    `json:"heartbeatIntervalSeconds"`
	NodeTimeoutSeconds       int    `json:"nodeTimeoutSeconds"`
}

// Register registers this node with the join token.
func (a *AgentClient) Register(ctx context.Context, req RegisterRequest) (*RegisterResponse, error) {
	req.JoinToken = a.joinToken
	var out RegisterResponse
	if err := a.do(ctx, http.MethodPost, "/api/v1/agents/register", req, &out, false); err != nil {
		return nil, err
	}
	a.SetCredential(out.Node, out.Credential)
	return &out, nil
}

// HeartbeatRequest is the payload sent on each heartbeat.
type HeartbeatRequest struct {
	System       *v1.SystemInfo   `json:"system,omitempty"`
	Runtimes     []v1.RuntimeInfo `json:"runtimes,omitempty"`
	Capacity     *v1.ResourceList `json:"capacity,omitempty"`
	Allocatable  *v1.ResourceList `json:"allocatable,omitempty"`
	Usage        v1.NodeUsage     `json:"usage"`
	AgentTime    time.Time        `json:"agentTime,omitempty"`
	AgentVersion string           `json:"agentVersion,omitempty"`
}

// HeartbeatResponse tells the agent what to run.
type HeartbeatResponse struct {
	Node                     string           `json:"node"`
	ServerTime               time.Time        `json:"serverTime"`
	HeartbeatIntervalSeconds int              `json:"heartbeatIntervalSeconds"`
	Allocations              []*v1.Allocation `json:"allocations"`
}

// Heartbeat reports node status and fetches the desired allocations.
func (a *AgentClient) Heartbeat(ctx context.Context, req HeartbeatRequest) (*HeartbeatResponse, error) {
	var out HeartbeatResponse
	err := a.do(ctx, http.MethodPost, "/api/v1/nodes/"+url.PathEscape(a.node)+"/heartbeat", req, &out, true)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return nil, ErrNodeNotFound
		}
		return nil, err
	}
	return &out, nil
}

// AllocationStatusRequest reports the state of one allocation.
type AllocationStatusRequest struct {
	Phase         string             `json:"phase"`
	Message       string             `json:"message,omitempty"`
	PID           int                `json:"pid,omitempty"`
	ContainerID   string             `json:"containerId,omitempty"`
	ExitCode      *int               `json:"exitCode,omitempty"`
	FailureReason string             `json:"failureReason,omitempty"`
	Health        string             `json:"health,omitempty"`
	Usage         v1.AllocationUsage `json:"usage"`
	StartedAt     *time.Time         `json:"startedAt,omitempty"`
	FinishedAt    *time.Time         `json:"finishedAt,omitempty"`
}

// ReportStatus sends an allocation state update.
// GetSecretData fetches decrypted values of a secret for injection into a
// workload. The request is authenticated as the node agent.
func (a *AgentClient) GetSecretData(ctx context.Context, namespace, secret string) (map[string]string, error) {
	path := "/api/v1/nodes/" + url.PathEscape(a.node) + "/secrets/" + url.PathEscape(namespace) + "/" + url.PathEscape(secret)
	var out struct {
		Data map[string]string `json:"data"`
	}
	if err := a.do(ctx, http.MethodGet, path, nil, &out, true); err != nil {
		return nil, err
	}
	return out.Data, nil
}

func (a *AgentClient) ReportStatus(ctx context.Context, namespace, alloc string, req AllocationStatusRequest) error {
	path := "/api/v1/nodes/" + url.PathEscape(a.node) + "/allocations/" + url.PathEscape(namespace) + "/" + url.PathEscape(alloc) + "/status"
	err := a.do(ctx, http.MethodPost, path, req, nil, true)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			if apiErr.StatusCode == http.StatusNotFound {
				return ErrAllocationGone
			}
			if apiErr.StatusCode == http.StatusForbidden {
				return ErrAllocationGone
			}
		}
	}
	return err
}

// LogLineInput is one log line sent by the agent.
type LogLineInput struct {
	Timestamp time.Time `json:"timestamp"`
	Stream    string    `json:"stream"`
	Message   string    `json:"message"`
}

// ShipLogs sends log lines for an allocation.
func (a *AgentClient) ShipLogs(ctx context.Context, namespace, alloc string, lines []LogLineInput) error {
	if len(lines) == 0 {
		return nil
	}
	path := "/api/v1/nodes/" + url.PathEscape(a.node) + "/allocations/" + url.PathEscape(namespace) + "/" + url.PathEscape(alloc) + "/logs"
	err := a.do(ctx, http.MethodPost, path, map[string]any{"lines": lines}, nil, true)
	if err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusNotFound || apiErr.StatusCode == http.StatusForbidden) {
			return ErrAllocationGone
		}
	}
	return err
}
