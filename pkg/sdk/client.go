// Package sdk is the official Go SDK for the Bowline API. It wraps the
// versioned REST API with typed methods and is used by bowlinectl and
// bowline-agent.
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
	"strconv"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
)

// APIError is a structured error returned by the Bowline API.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
	Details    any
}

func (e *APIError) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("bowline API error (HTTP %d): %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("%s (HTTP %d): %s", e.Code, e.StatusCode, e.Message)
}

// Config configures a user Client.
type Config struct {
	// Server is the base URL, for example https://bowline.example.com:8443.
	Server string
	// Token is a bearer token from Login or an API token.
	Token string
	// HTTPClient overrides the default client (30s timeout).
	HTTPClient *http.Client
}

// Client talks to the Bowline API as a user.
type Client struct {
	base   string
	token  string
	hc     *http.Client
	stream *http.Client
}

// New creates a Client.
func New(cfg Config) (*Client, error) {
	if strings.TrimSpace(cfg.Server) == "" {
		return nil, errors.New("sdk: server URL is required")
	}
	u, err := url.Parse(cfg.Server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("sdk: invalid server URL %q", cfg.Server)
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	stream := cfg.HTTPClient
	if stream == nil {
		stream = &http.Client{} // no total timeout for long-lived streams
	}
	return &Client{base: strings.TrimRight(cfg.Server, "/"), token: cfg.Token, hc: hc, stream: stream}, nil
}

// SetToken replaces the bearer token.
func (c *Client) SetToken(token string) { c.token = token }

// Token returns the current bearer token.
func (c *Client) Token() string { return c.token }

func decodeAPIError(status int, body []byte) error {
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Details any    `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err == nil && (env.Error.Code != "" || env.Error.Message != "") {
		return &APIError{StatusCode: status, Code: env.Error.Code, Message: env.Error.Message, Details: env.Error.Details}
	}
	msg := strings.TrimSpace(string(body))
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	if msg == "" {
		msg = http.StatusText(status)
	}
	return &APIError{StatusCode: status, Message: msg}
}

func (c *Client) do(ctx context.Context, method, path string, query url.Values, body any, out any) error {
	u := c.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "bowline-sdk")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.hc.Do(req)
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

func (c *Client) streamRequest(ctx context.Context, method, path string, query url.Values) (*http.Response, error) {
	u := c.base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/x-ndjson")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.stream.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		return nil, decodeAPIError(resp.StatusCode, data)
	}
	return resp, nil
}

// --- Auth ---

// LoginResponse is returned by Login.
type LoginResponse struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
	User      struct {
		Name        string   `json:"name"`
		DisplayName string   `json:"displayName"`
		Roles       []string `json:"roles"`
	} `json:"user"`
}

// Login exchanges credentials for a session token.
func (c *Client) Login(ctx context.Context, username, password string) (*LoginResponse, error) {
	var out LoginResponse
	if err := c.do(ctx, http.MethodPost, "/api/v1/auth/login", nil, map[string]string{"username": username, "password": password}, &out); err != nil {
		return nil, err
	}
	c.token = out.Token
	return &out, nil
}

// MeResponse describes the current user and permissions.
type MeResponse struct {
	User struct {
		Name        string   `json:"name"`
		DisplayName string   `json:"displayName"`
		Type        string   `json:"type"`
		Roles       []string `json:"roles"`
	} `json:"user"`
	Permissions map[string][]string `json:"permissions"`
}

// Me returns the current user.
func (c *Client) Me(ctx context.Context) (*MeResponse, error) {
	var out MeResponse
	return &out, c.do(ctx, http.MethodGet, "/api/v1/auth/me", nil, nil, &out)
}

// Version returns the server build version.
func (c *Client) Version(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/version", nil, nil, &out)
}

// Discovery returns API discovery information.
func (c *Client) Discovery(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1", nil, nil, &out)
}

// --- generic list helper ---

func listOf[T any](ctx context.Context, c *Client, path string, query url.Values) ([]T, error) {
	var out struct {
		Items []T `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, path, query, nil, &out); err != nil {
		return nil, err
	}
	if out.Items == nil {
		out.Items = []T{}
	}
	return out.Items, nil
}

// --- Workloads ---

func (c *Client) ListWorkloads(ctx context.Context, namespace string) ([]*v1.Workload, error) {
	q := url.Values{}
	if namespace != "" {
		q.Set("namespace", namespace)
	}
	return listOf[*v1.Workload](ctx, c, "/api/v1/workloads", q)
}

func (c *Client) GetWorkload(ctx context.Context, namespace, name string) (*v1.Workload, error) {
	var w v1.Workload
	return &w, c.do(ctx, http.MethodGet, "/api/v1/workloads/"+url.PathEscape(namespace)+"/"+url.PathEscape(name), nil, nil, &w)
}

func (c *Client) CreateWorkload(ctx context.Context, w *v1.Workload) (*v1.Workload, error) {
	var out v1.Workload
	return &out, c.do(ctx, http.MethodPost, "/api/v1/workloads", nil, w, &out)
}

// UpdateWorkload replaces a workload. The workload metadata.resourceVersion
// must be set to the version that was read.
func (c *Client) UpdateWorkload(ctx context.Context, w *v1.Workload) (*v1.Workload, error) {
	var out v1.Workload
	return &out, c.do(ctx, http.MethodPut, "/api/v1/workloads/"+url.PathEscape(w.Metadata.Namespace)+"/"+url.PathEscape(w.Metadata.Name), nil, w, &out)
}

func (c *Client) ScaleWorkload(ctx context.Context, namespace, name string, replicas int32) (*v1.Workload, error) {
	var out v1.Workload
	return &out, c.do(ctx, http.MethodPost, "/api/v1/workloads/"+url.PathEscape(namespace)+"/"+url.PathEscape(name)+"/scale", nil, map[string]int32{"replicas": replicas}, &out)
}

// DeleteWorkloadResult is returned by DeleteWorkload.
type DeleteWorkloadResult struct {
	Deleted            string `json:"deleted"`
	AllocationsRemoved int    `json:"allocationsRemoved"`
}

func (c *Client) DeleteWorkload(ctx context.Context, namespace, name string) (*DeleteWorkloadResult, error) {
	var out DeleteWorkloadResult
	return &out, c.do(ctx, http.MethodDelete, "/api/v1/workloads/"+url.PathEscape(namespace)+"/"+url.PathEscape(name), nil, nil, &out)
}

// ValidationResult is returned by ValidateWorkload.
type ValidationResult struct {
	Valid     bool             `json:"valid"`
	Errors    []map[string]any `json:"errors"`
	Defaulted *v1.Workload     `json:"defaulted"`
}

func (c *Client) ValidateWorkload(ctx context.Context, w *v1.Workload) (*ValidationResult, error) {
	var out ValidationResult
	return &out, c.do(ctx, http.MethodPost, "/api/v1/workloads/validate", nil, w, &out)
}

// --- Nodes ---

func (c *Client) ListNodes(ctx context.Context) ([]*v1.Node, error) {
	return listOf[*v1.Node](ctx, c, "/api/v1/nodes", nil)
}

func (c *Client) GetNode(ctx context.Context, name string) (*v1.Node, error) {
	var n v1.Node
	return &n, c.do(ctx, http.MethodGet, "/api/v1/nodes/"+url.PathEscape(name), nil, nil, &n)
}

// NodePatch describes patchable node fields.
type NodePatch struct {
	Unschedulable *bool             `json:"unschedulable,omitempty"`
	CordonReason  *string           `json:"cordonReason,omitempty"`
	Labels        map[string]string `json:"labels,omitempty"`
	RemoveLabels  []string          `json:"removeLabels,omitempty"`
}

func (c *Client) PatchNode(ctx context.Context, name string, patch NodePatch) (*v1.Node, error) {
	var n v1.Node
	return &n, c.do(ctx, http.MethodPatch, "/api/v1/nodes/"+url.PathEscape(name), nil, patch, &n)
}

func (c *Client) DeleteNode(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/nodes/"+url.PathEscape(name), nil, nil, nil)
}

// --- Allocations ---

// AllocationQuery filters ListAllocations.
type AllocationQuery struct {
	Namespace string
	Node      string
	Workload  string
	Phase     string
}

func (c *Client) ListAllocations(ctx context.Context, f AllocationQuery) ([]*v1.Allocation, error) {
	q := url.Values{}
	if f.Namespace != "" {
		q.Set("namespace", f.Namespace)
	}
	if f.Node != "" {
		q.Set("node", f.Node)
	}
	if f.Workload != "" {
		q.Set("workload", f.Workload)
	}
	if f.Phase != "" {
		q.Set("phase", f.Phase)
	}
	return listOf[*v1.Allocation](ctx, c, "/api/v1/allocations", q)
}

func (c *Client) GetAllocation(ctx context.Context, namespace, name string) (*v1.Allocation, error) {
	var a v1.Allocation
	return &a, c.do(ctx, http.MethodGet, "/api/v1/allocations/"+url.PathEscape(namespace)+"/"+url.PathEscape(name), nil, nil, &a)
}

// DiagnosisResponse is returned by AllocationDiagnosis.
type DiagnosisResponse struct {
	Allocation    string           `json:"allocation"`
	Namespace     string           `json:"namespace"`
	Phase         string           `json:"phase"`
	FailureReason string           `json:"failureReason"`
	Hypotheses    []map[string]any `json:"hypotheses"`
	Uncertainty   string           `json:"uncertainty"`
}

func (c *Client) AllocationDiagnosis(ctx context.Context, namespace, name string) (*DiagnosisResponse, error) {
	var out DiagnosisResponse
	return &out, c.do(ctx, http.MethodGet, "/api/v1/allocations/"+url.PathEscape(namespace)+"/"+url.PathEscape(name)+"/diagnosis", nil, nil, &out)
}

// --- Logs and events ---

func (c *Client) AllocationLogs(ctx context.Context, namespace, name string, tail int) ([]v1.LogLine, error) {
	q := url.Values{}
	q.Set("tail", strconv.Itoa(tail))
	return listOf[v1.LogLine](ctx, c, "/api/v1/allocations/"+url.PathEscape(namespace)+"/"+url.PathEscape(name)+"/logs", q)
}

func (c *Client) WorkloadLogs(ctx context.Context, namespace, name string, tail int) ([]v1.LogLine, error) {
	q := url.Values{"tail": []string{strconv.Itoa(tail)}}
	return listOf[v1.LogLine](ctx, c, "/api/v1/workloads/"+url.PathEscape(namespace)+"/"+url.PathEscape(name)+"/logs", q)
}

// StreamLogs opens a log stream (newline-delimited JSON of v1.LogLine). The
// caller must close the body.
func (c *Client) StreamLogs(ctx context.Context, query url.Values) (io.ReadCloser, error) {
	resp, err := c.streamRequest(ctx, http.MethodGet, "/api/v1/logs/stream", query)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// WorkloadStreamLogs follows one workload's logs.
func (c *Client) WorkloadStreamLogs(ctx context.Context, namespace, name string, tail int) (io.ReadCloser, error) {
	q := url.Values{"workload": []string{name}, "namespace": []string{namespace}, "tail": []string{strconv.Itoa(tail)}}
	resp, err := c.streamRequest(ctx, http.MethodGet, "/api/v1/workloads/"+url.PathEscape(namespace)+"/"+url.PathEscape(name)+"/logs", q)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// EventQuery filters ListEvents.
type EventQuery struct {
	Kind      string
	Namespace string
	Name      string
	Severity  string
	Limit     int
}

func (c *Client) ListEvents(ctx context.Context, f EventQuery) ([]v1.Event, error) {
	q := url.Values{}
	if f.Kind != "" {
		q.Set("kind", f.Kind)
	}
	if f.Namespace != "" {
		q.Set("namespace", f.Namespace)
	}
	if f.Name != "" {
		q.Set("name", f.Name)
	}
	if f.Severity != "" {
		q.Set("severity", f.Severity)
	}
	if f.Limit > 0 {
		q.Set("limit", strconv.Itoa(f.Limit))
	}
	return listOf[v1.Event](ctx, c, "/api/v1/events", q)
}

// Watch opens the change stream (newline-delimited JSON of watch events).
func (c *Client) Watch(ctx context.Context, since int64, kinds string) (io.ReadCloser, error) {
	q := url.Values{}
	if since > 0 {
		q.Set("since", strconv.FormatInt(since, 10))
	}
	if kinds != "" {
		q.Set("kinds", kinds)
	}
	resp, err := c.streamRequest(ctx, http.MethodGet, "/api/v1/watch", q)
	if err != nil {
		return nil, err
	}
	return resp.Body, nil
}

// --- Clusters ---

func (c *Client) ListClusters(ctx context.Context) ([]*v1.Cluster, error) {
	return listOf[*v1.Cluster](ctx, c, "/api/v1/clusters", nil)
}

func (c *Client) GetCluster(ctx context.Context, name string) (*v1.Cluster, error) {
	var cl v1.Cluster
	return &cl, c.do(ctx, http.MethodGet, "/api/v1/clusters/"+url.PathEscape(name), nil, nil, &cl)
}

func (c *Client) JoinToken(ctx context.Context, cluster string) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/clusters/"+url.PathEscape(cluster)+"/join-token", nil, nil, &out)
}

func (c *Client) RotateJoinToken(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodPost, "/api/v1/access/join-token/rotate", nil, nil, &out)
}

// --- Scheduler ---

func (c *Client) SchedulerPolicy(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/scheduler/policy", nil, nil, &out)
}

func (c *Client) ListDecisions(ctx context.Context, namespace, workload string) ([]*v1.SchedulerDecision, error) {
	q := url.Values{}
	if namespace != "" {
		q.Set("namespace", namespace)
	}
	if workload != "" {
		q.Set("workload", workload)
	}
	return listOf[*v1.SchedulerDecision](ctx, c, "/api/v1/scheduler/decisions", q)
}

func (c *Client) ExplainScheduling(ctx context.Context, namespace, workload string) (map[string]any, error) {
	q := url.Values{"workload": []string{workload}}
	if namespace != "" {
		q.Set("namespace", namespace)
	}
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/scheduler/explain", q, nil, &out)
}

func (c *Client) SimulateScheduling(ctx context.Context, req map[string]any) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodPost, "/api/v1/scheduler/simulate", nil, req, &out)
}

// --- Intelligence ---

func (c *Client) GetSecretData(ctx context.Context, node, namespace, secret string) (map[string]string, error) {
	path := "/api/v1/nodes/" + url.PathEscape(node) + "/secrets/" + url.PathEscape(namespace) + "/" + url.PathEscape(secret)
	var out struct {
		Data map[string]string `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, path, nil, nil, &out); err != nil {
		return nil, err
	}
	return out.Data, nil
}

func (c *Client) IntelligenceAssessment(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/intelligence/assessment", nil, nil, &out)
}

func (c *Client) IntelligenceForecast(ctx context.Context, node string) (map[string]any, error) {
	q := url.Values{}
	if node != "" {
		q.Set("node", node)
	}
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/intelligence/forecast", q, nil, &out)
}

func (c *Client) IntelligenceAnomalies(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/intelligence/anomalies", nil, nil, &out)
}

func (c *Client) IntelligenceFragmentation(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/intelligence/fragmentation", nil, nil, &out)
}

func (c *Client) WorkloadRisk(ctx context.Context, namespace, name string) (map[string]any, error) {
	q := url.Values{"namespace": []string{namespace}, "name": []string{name}}
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/intelligence/risk", q, nil, &out)
}

func (c *Client) ProposedRisk(ctx context.Context, w *v1.Workload) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodPost, "/api/v1/intelligence/risk", nil, w, &out)
}

func (c *Client) Incident(ctx context.Context, namespace, name string) (map[string]any, error) {
	q := url.Values{"namespace": []string{namespace}, "name": []string{name}}
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/intelligence/incidents", q, nil, &out)
}

func (c *Client) Twin(ctx context.Context, req any) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodPost, "/api/v1/intelligence/twin", nil, req, &out)
}

// RecommendationQuery filters ListRecommendations.
type RecommendationQuery struct {
	Kind     string
	Severity string
	State    string
}

func (c *Client) ListRecommendations(ctx context.Context, f RecommendationQuery) ([]*v1.Recommendation, error) {
	q := url.Values{}
	if f.Kind != "" {
		q.Set("kind", f.Kind)
	}
	if f.Severity != "" {
		q.Set("severity", f.Severity)
	}
	if f.State != "" {
		q.Set("state", f.State)
	}
	return listOf[*v1.Recommendation](ctx, c, "/api/v1/recommendations", q)
}

func (c *Client) DismissRecommendation(ctx context.Context, namespace, name, reason string) (*v1.Recommendation, error) {
	var out v1.Recommendation
	return &out, c.do(ctx, http.MethodPost, "/api/v1/recommendations/"+url.PathEscape(namespace)+"/"+url.PathEscape(name)+"/dismiss", nil, map[string]string{"reason": reason}, &out)
}

// --- Automation ---

func (c *Client) ListPolicies(ctx context.Context) ([]*v1.AutomationPolicy, error) {
	return listOf[*v1.AutomationPolicy](ctx, c, "/api/v1/automation/policies", nil)
}

func (c *Client) GetPolicy(ctx context.Context, name string) (*v1.AutomationPolicy, error) {
	var p v1.AutomationPolicy
	return &p, c.do(ctx, http.MethodGet, "/api/v1/automation/policies/"+url.PathEscape(name), nil, nil, &p)
}

func (c *Client) CreatePolicy(ctx context.Context, p *v1.AutomationPolicy) (*v1.AutomationPolicy, error) {
	var out v1.AutomationPolicy
	return &out, c.do(ctx, http.MethodPost, "/api/v1/automation/policies", nil, p, &out)
}

func (c *Client) UpdatePolicy(ctx context.Context, p *v1.AutomationPolicy) (*v1.AutomationPolicy, error) {
	var out v1.AutomationPolicy
	return &out, c.do(ctx, http.MethodPut, "/api/v1/automation/policies/"+url.PathEscape(p.Metadata.Name), nil, p, &out)
}

func (c *Client) DeletePolicy(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/automation/policies/"+url.PathEscape(name), nil, nil, nil)
}

func (c *Client) ListActions(ctx context.Context, state string) ([]*v1.AutomationAction, error) {
	q := url.Values{}
	if state != "" {
		q.Set("state", state)
	}
	return listOf[*v1.AutomationAction](ctx, c, "/api/v1/automation/actions", q)
}

func (c *Client) ListApprovals(ctx context.Context, state string) ([]*v1.Approval, error) {
	q := url.Values{}
	if state != "" {
		q.Set("state", state)
	}
	return listOf[*v1.Approval](ctx, c, "/api/v1/automation/approvals", q)
}

func (c *Client) Approve(ctx context.Context, name, reason string) (*v1.Approval, error) {
	var out v1.Approval
	return &out, c.do(ctx, http.MethodPost, "/api/v1/automation/approvals/"+url.PathEscape(name)+"/approve", nil, map[string]string{"reason": reason}, &out)
}

func (c *Client) Reject(ctx context.Context, name, reason string) (*v1.Approval, error) {
	var out v1.Approval
	return &out, c.do(ctx, http.MethodPost, "/api/v1/automation/approvals/"+url.PathEscape(name)+"/reject", nil, map[string]string{"reason": reason}, &out)
}

// --- Access ---

type UserView struct {
	v1.User
	Roles []string `json:"roles"`
}

func (c *Client) ListUsers(ctx context.Context) ([]UserView, error) {
	return listOf[UserView](ctx, c, "/api/v1/access/users", nil)
}

type CreateUserRequest struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName,omitempty"`
	Password    string `json:"password"`
	Role        string `json:"role,omitempty"`
}

func (c *Client) CreateUser(ctx context.Context, req CreateUserRequest) (*UserView, error) {
	var out UserView
	return &out, c.do(ctx, http.MethodPost, "/api/v1/access/users", nil, req, &out)
}

type UpdateUserRequest struct {
	DisplayName *string `json:"displayName,omitempty"`
	Password    *string `json:"password,omitempty"`
	Disabled    *bool   `json:"disabled,omitempty"`
}

func (c *Client) UpdateUser(ctx context.Context, name string, req UpdateUserRequest) (*UserView, error) {
	var out UserView
	return &out, c.do(ctx, http.MethodPut, "/api/v1/access/users/"+url.PathEscape(name), nil, req, &out)
}

func (c *Client) DeleteUser(ctx context.Context, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/access/users/"+url.PathEscape(name), nil, nil, nil)
}

func (c *Client) ListRoles(ctx context.Context) ([]*v1.Role, error) {
	return listOf[*v1.Role](ctx, c, "/api/v1/access/roles", nil)
}

func (c *Client) ListRoleBindings(ctx context.Context) ([]*v1.RoleBinding, error) {
	return listOf[*v1.RoleBinding](ctx, c, "/api/v1/access/rolebindings", nil)
}

func (c *Client) CreateRoleBinding(ctx context.Context, b *v1.RoleBinding) (*v1.RoleBinding, error) {
	var out v1.RoleBinding
	return &out, c.do(ctx, http.MethodPost, "/api/v1/access/rolebindings", nil, b, &out)
}

// AuditQuery filters ListAudit.
type AuditQuery struct {
	Actor    string
	Resource string
	Verb     string
	Limit    int
}

func (c *Client) ListAudit(ctx context.Context, f AuditQuery) ([]v1.AuditRecord, error) {
	q := url.Values{}
	if f.Actor != "" {
		q.Set("actor", f.Actor)
	}
	if f.Resource != "" {
		q.Set("resource", f.Resource)
	}
	if f.Verb != "" {
		q.Set("verb", f.Verb)
	}
	if f.Limit > 0 {
		q.Set("limit", strconv.Itoa(f.Limit))
	}
	return listOf[v1.AuditRecord](ctx, c, "/api/v1/access/audit", q)
}

// --- Secrets ---

func (c *Client) ListSecrets(ctx context.Context, namespace string) ([]*v1.Secret, error) {
	q := url.Values{}
	if namespace != "" {
		q.Set("namespace", namespace)
	}
	return listOf[*v1.Secret](ctx, c, "/api/v1/secrets", q)
}

func (c *Client) CreateSecret(ctx context.Context, name, namespace, secretType string, data map[string]string) (*v1.Secret, error) {
	body := map[string]any{"name": name, "namespace": namespace, "type": secretType, "data": data}
	var out v1.Secret
	return &out, c.do(ctx, http.MethodPost, "/api/v1/secrets", nil, body, &out)
}

func (c *Client) DeleteSecret(ctx context.Context, namespace, name string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/secrets/"+url.PathEscape(namespace)+"/"+url.PathEscape(name), nil, nil, nil)
}

// --- Metrics and system ---

func (c *Client) ClusterMetrics(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/metrics/cluster", nil, nil, &out)
}

func (c *Client) MetricHistory(ctx context.Context, kind, name, namespace, metric string, windowSeconds int) (map[string]any, error) {
	q := url.Values{"kind": []string{kind}, "metric": []string{metric}, "windowSeconds": []string{strconv.Itoa(windowSeconds)}}
	if name != "" {
		q.Set("name", name)
	}
	if namespace != "" {
		q.Set("namespace", namespace)
	}
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/metrics/history", q, nil, &out)
}

func (c *Client) RuntimeOverview(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/runtime", nil, nil, &out)
}

func (c *Client) SystemInfo(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/system/info", nil, nil, &out)
}

func (c *Client) SystemHealth(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/system/health", nil, nil, &out)
}

func (c *Client) SystemControllers(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/system/controllers", nil, nil, &out)
}

func (c *Client) SystemDiagnostics(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/system/diagnostics", nil, nil, &out)
}

func (c *Client) Config(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.do(ctx, http.MethodGet, "/api/v1/config", nil, nil, &out)
}

// DownloadBackup downloads a consistent database snapshot. The caller must
// close the body.
func (c *Client) DownloadBackup(ctx context.Context) (io.ReadCloser, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/v1/system/backup", nil)
	if err != nil {
		return nil, "", err
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.stream.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("request failed: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		return nil, "", decodeAPIError(resp.StatusCode, data)
	}
	name := "bowline-backup.db"
	if cd := resp.Header.Get("Content-Disposition"); cd != "" {
		if _, after, ok := strings.Cut(cd, "filename="); ok {
			name = strings.Trim(after, `"`)
		}
	}
	return resp.Body, name, nil
}
