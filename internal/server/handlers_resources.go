package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/storage"
	"github.com/Mujtaba2598/Bowline/pkg/intelligence"
	"github.com/Mujtaba2598/Bowline/pkg/validation"
)

func queryInt(r *http.Request, key string, def int) int {
	v := r.URL.Query().Get(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return n
}

func (s *Server) emit(ctx context.Context, ev *v1.Event) {
	s.bus.Emit(ctx, ev)
}

// --- Clusters ---

func (s *Server) handleListClusters(w http.ResponseWriter, r *http.Request) {
	list, err := storage.Clusters.List(r.Context(), s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleGetCluster(w http.ResponseWriter, r *http.Request) {
	cl, err := storage.Clusters.Get(r.Context(), s.store, "", r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, cl)
}

func (s *Server) handleCreateCluster(w http.ResponseWriter, r *http.Request) {
	var cl v1.Cluster
	if err := decodeJSON(r, &cl); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if fe := validation.ValidateName("metadata.name", cl.Metadata.Name); fe != nil {
		writeError(w, http.StatusUnprocessableEntity, "InvalidCluster", fe.Message, fe)
		return
	}
	if fe := validation.ValidateName("spec.region", cl.Spec.Region); cl.Spec.Region != "" && fe != nil {
		writeError(w, http.StatusUnprocessableEntity, "InvalidCluster", "spec.region: "+fe.Message)
		return
	}
	if ferrs := validation.ValidateLabels("spec.labels", cl.Spec.Labels); len(ferrs) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidCluster", "cluster validation failed", ferrs)
		return
	}
	cl.TypeMeta = v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindCluster}
	cl.Metadata.Namespace = ""
	cl.Metadata.ResourceVersion = 0
	if err := storage.Clusters.Create(r.Context(), s.store, &cl); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, "", cl.Metadata.Name, "cluster created")
	s.emit(r.Context(), &v1.Event{Type: v1.EventNormal, Reason: "ClusterCreated", Severity: v1.SeverityInfo, Source: "api", Actor: principalFrom(r).Name,
		Message: fmt.Sprintf("cluster %s created", cl.Metadata.Name), Kind: v1.KindCluster, Name: cl.Metadata.Name})
	writeJSON(w, http.StatusCreated, &cl)
}

func (s *Server) handleUpdateCluster(w http.ResponseWriter, r *http.Request) {
	var in v1.Cluster
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if in.Metadata.ResourceVersion == 0 {
		writeError(w, http.StatusPreconditionRequired, "PreconditionRequired", "metadata.resourceVersion is required for updates")
		return
	}
	if in.Spec.Region != "" {
		if fe := validation.ValidateName("spec.region", in.Spec.Region); fe != nil {
			writeError(w, http.StatusUnprocessableEntity, "InvalidCluster", "spec.region: "+fe.Message)
			return
		}
	}
	ctx := r.Context()
	name := r.PathValue("name")
	cur, err := storage.Clusters.Get(ctx, s.store, "", name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	cur.Spec = in.Spec
	cur.Metadata.Labels = in.Metadata.Labels
	cur.Metadata.Annotations = in.Metadata.Annotations
	cur.Metadata.ResourceVersion = in.Metadata.ResourceVersion
	if err := storage.Clusters.Update(ctx, s.store, cur); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, "", name, "cluster updated")
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDeleteCluster(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := r.PathValue("name")
	if name == v1.DefaultCluster {
		writeError(w, http.StatusConflict, "Conflict", "the default cluster cannot be deleted")
		return
	}
	nodes, err := storage.Nodes.List(ctx, s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	for _, n := range nodes {
		if (n.Spec.Cluster == "" && name == v1.DefaultCluster) || n.Spec.Cluster == name {
			writeError(w, http.StatusConflict, "Conflict", fmt.Sprintf("cluster %q still has node %q", name, n.Metadata.Name))
			return
		}
	}
	if _, err := storage.Clusters.Delete(ctx, s.store, "", name); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, "", name, "cluster deleted")
	w.WriteHeader(http.StatusNoContent)
}

// --- Nodes ---

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	list, err := storage.Nodes.List(r.Context(), s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleGetNode(w http.ResponseWriter, r *http.Request) {
	n, err := storage.Nodes.Get(r.Context(), s.store, "", r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

type patchNodeRequest struct {
	Unschedulable *bool             `json:"unschedulable,omitempty"`
	CordonReason  *string           `json:"cordonReason,omitempty"`
	Labels        map[string]string `json:"labels,omitempty"`
	RemoveLabels  []string          `json:"removeLabels,omitempty"`
}

func (s *Server) handlePatchNode(w http.ResponseWriter, r *http.Request) {
	var req patchNodeRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	ctx := r.Context()
	name := r.PathValue("name")
	n, err := storage.Nodes.Get(ctx, s.store, "", name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	changed := false
	wasCordoned := n.Spec.Unschedulable
	if len(req.Labels) > 0 || len(req.RemoveLabels) > 0 {
		if ferrs := validation.ValidateLabels("labels", req.Labels); len(ferrs) > 0 {
			writeError(w, http.StatusUnprocessableEntity, "InvalidNode", "label validation failed", ferrs)
			return
		}
		if n.Spec.Labels == nil {
			n.Spec.Labels = map[string]string{}
		}
		for k, v := range req.Labels {
			if n.Spec.Labels[k] != v {
				n.Spec.Labels[k] = v
				changed = true
			}
		}
		for _, k := range req.RemoveLabels {
			if _, ok := n.Spec.Labels[k]; ok {
				delete(n.Spec.Labels, k)
				changed = true
			}
		}
	}
	if req.Unschedulable != nil && *req.Unschedulable != n.Spec.Unschedulable {
		n.Spec.Unschedulable = *req.Unschedulable
		changed = true
		if !*req.Unschedulable {
			n.Spec.CordonReason = ""
		}
	}
	if req.CordonReason != nil && n.Spec.Unschedulable {
		n.Spec.CordonReason = *req.CordonReason
		changed = true
	}
	if !changed {
		writeJSON(w, http.StatusOK, n)
		return
	}
	if err := storage.Nodes.Update(ctx, s.store, n); err != nil {
		writeStorageError(w, err)
		return
	}
	actor := principalFrom(r).Name
	if n.Spec.Unschedulable != wasCordoned {
		reason := "NodeCordoned"
		msg := fmt.Sprintf("node %s cordoned by %s", name, actor)
		if !n.Spec.Unschedulable {
			reason = "NodeUncordoned"
			msg = fmt.Sprintf("node %s uncordoned by %s", name, actor)
		}
		s.emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: reason, Severity: v1.SeverityInfo, Source: "api", Actor: actor, Message: msg, Kind: v1.KindNode, Name: name})
	}
	setAudit(r, "", name, "node updated")
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := r.PathValue("name")
	n, err := storage.Nodes.Get(ctx, s.store, "", name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	if n.Status.Phase == v1.NodeReady {
		writeError(w, http.StatusConflict, "Conflict", "node is ready; stop its agent and wait for the node to become NotReady before deleting it")
		return
	}
	if _, err := storage.Nodes.Delete(ctx, s.store, "", name); err != nil {
		writeStorageError(w, err)
		return
	}
	if err := s.store.DeleteNodeCredential(ctx, name); err != nil {
		s.log.Warn("failed to delete node credential", "node", name, "error", err)
	}
	// Remove allocations that were bound to this node.
	allocs, _ := storage.Allocations.List(ctx, s.store, "")
	for _, a := range allocs {
		if a.Spec.Node == name {
			if _, derr := storage.Allocations.Delete(ctx, s.store, a.Metadata.Namespace, a.Metadata.Name); derr != nil && !errors.Is(derr, storage.ErrNotFound) {
				s.log.Warn("failed to remove allocation of deleted node", "allocation", a.Metadata.Name, "error", derr)
			}
		}
	}
	setAudit(r, "", name, "node deleted")
	s.emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "NodeDeleted", Severity: v1.SeverityInfo, Source: "api", Actor: principalFrom(r).Name,
		Message: fmt.Sprintf("node %s deleted by %s", name, principalFrom(r).Name), Kind: v1.KindNode, Name: name})
	w.WriteHeader(http.StatusNoContent)
}

// --- Workloads ---

// decodeWorkload decodes a workload manifest and defaults replicas to 1 when
// the field is omitted.
func decodeWorkload(r *http.Request) (*v1.Workload, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes))
	if err != nil {
		return nil, errors.New("could not read request body")
	}
	defer r.Body.Close()
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, errors.New("request body is required")
	}
	var probe struct {
		Spec map[string]json.RawMessage `json:"spec"`
	}
	if err := json.Unmarshal(body, &probe); err == nil {
		if _, ok := probe.Spec["replicas"]; !ok {
			// Re-inject replicas: 1 only when the field is absent.
			var raw map[string]json.RawMessage
			if json.Unmarshal(body, &raw) == nil {
				if _, ok := raw["spec"]; !ok {
					raw["spec"] = json.RawMessage(`{}`)
				}
				var spec map[string]json.RawMessage
				if json.Unmarshal(raw["spec"], &spec) == nil {
					if _, ok := spec["replicas"]; !ok {
						spec["replicas"] = json.RawMessage("1")
						sb, _ := json.Marshal(spec)
						raw["spec"] = sb
						body, _ = json.Marshal(raw)
					}
				}
			}
		}
	}
	var w v1.Workload
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&w); err != nil {
		return nil, fmt.Errorf("invalid workload manifest: %w", err)
	}
	return &w, nil
}

func (s *Server) handleListWorkloads(w http.ResponseWriter, r *http.Request) {
	opts := storage.ListOptions{}
	if sel := r.URL.Query().Get("label"); sel != "" {
		opts.LabelSelector = map[string]string{}
		for _, pair := range strings.Split(sel, ",") {
			k, v, ok := strings.Cut(pair, "=")
			if ok && k != "" {
				opts.LabelSelector[k] = v
			}
		}
	}
	list, err := storage.Workloads.List(r.Context(), s.store, r.URL.Query().Get("namespace"), opts)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleValidateWorkload(w http.ResponseWriter, r *http.Request) {
	wl, err := decodeWorkload(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	validation.DefaultWorkload(wl)
	fe := validation.ValidateWorkload(wl)
	writeJSON(w, http.StatusOK, map[string]any{"valid": len(fe) == 0, "errors": fe, "defaulted": wl})
}

func (s *Server) handleCreateWorkload(w http.ResponseWriter, r *http.Request) {
	wl, err := decodeWorkload(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	validation.DefaultWorkload(wl)
	if fe := validation.ValidateWorkload(wl); len(fe) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidWorkload", "workload validation failed", fe)
		return
	}
	ctx := r.Context()
	if _, err := storage.Clusters.Get(ctx, s.store, "", wl.Spec.Cluster); errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusUnprocessableEntity, "InvalidWorkload", fmt.Sprintf("cluster %q does not exist", wl.Spec.Cluster))
		return
	} else if err != nil {
		writeStorageError(w, err)
		return
	}
	wl.TypeMeta = v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindWorkload}
	wl.Metadata.UID = ""
	wl.Metadata.ResourceVersion = 0
	wl.Metadata.Generation = 0
	wl.Metadata.CreatedAt = time.Time{}
	wl.Metadata.UpdatedAt = time.Time{}
	wl.Status = v1.WorkloadStatus{}
	if err := storage.Workloads.Create(ctx, s.store, wl); err != nil {
		writeStorageError(w, err)
		return
	}
	actor := principalFrom(r).Name
	setAudit(r, wl.Metadata.Namespace, wl.Metadata.Name, fmt.Sprintf("workload created with %d replicas on runtime %s", wl.Spec.Replicas, wl.Spec.Runtime))
	s.emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "WorkloadCreated", Severity: v1.SeverityInfo, Source: "api", Actor: actor,
		Message: fmt.Sprintf("workload %s/%s created (%d replicas, runtime %s)", wl.Metadata.Namespace, wl.Metadata.Name, wl.Spec.Replicas, wl.Spec.Runtime),
		Kind:    v1.KindWorkload, Namespace: wl.Metadata.Namespace, Name: wl.Metadata.Name})
	writeJSON(w, http.StatusCreated, wl)
}

func (s *Server) handleGetWorkload(w http.ResponseWriter, r *http.Request) {
	wl, err := storage.Workloads.Get(r.Context(), s.store, r.PathValue("namespace"), r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wl)
}

func (s *Server) handleUpdateWorkload(w http.ResponseWriter, r *http.Request) {
	wl, err := decodeWorkload(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	ctx := r.Context()
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	if wl.Metadata.ResourceVersion == 0 {
		writeError(w, http.StatusPreconditionRequired, "PreconditionRequired", "metadata.resourceVersion is required for updates; read the workload first and send the version back")
		return
	}
	if wl.Metadata.Name != "" && wl.Metadata.Name != name {
		writeError(w, http.StatusUnprocessableEntity, "InvalidWorkload", "metadata.name in the body does not match the URL")
		return
	}
	wl.Metadata.Namespace = ns
	wl.Metadata.Name = name
	validation.DefaultWorkload(wl)
	if fe := validation.ValidateWorkload(wl); len(fe) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidWorkload", "workload validation failed", fe)
		return
	}
	cur, err := storage.Workloads.Get(ctx, s.store, ns, name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	if cur.Metadata.ResourceVersion != wl.Metadata.ResourceVersion {
		writeError(w, http.StatusConflict, "Conflict", fmt.Sprintf("workload is at version %d, update was based on %d; read it again and retry", cur.Metadata.ResourceVersion, wl.Metadata.ResourceVersion))
		return
	}
	oldReplicas := cur.Spec.Replicas
	cur.Spec = wl.Spec
	cur.Metadata.Labels = wl.Metadata.Labels
	cur.Metadata.Annotations = wl.Metadata.Annotations
	if err := storage.Workloads.Update(ctx, s.store, cur); err != nil {
		writeStorageError(w, err)
		return
	}
	actor := principalFrom(r).Name
	setAudit(r, ns, name, fmt.Sprintf("workload updated (replicas %d -> %d)", oldReplicas, cur.Spec.Replicas))
	s.emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "WorkloadUpdated", Severity: v1.SeverityInfo, Source: "api", Actor: actor,
		Message: fmt.Sprintf("workload %s/%s updated by %s (generation %d)", ns, name, actor, cur.Metadata.Generation), Kind: v1.KindWorkload, Namespace: ns, Name: name})
	writeJSON(w, http.StatusOK, cur)
}

type scaleRequest struct {
	Replicas *int32 `json:"replicas"`
}

func (s *Server) scaleWorkload(w http.ResponseWriter, r *http.Request, ns, name string, replicas int32) {
	ctx := r.Context()
	if replicas < 0 || replicas > 1000 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidScale", "replicas must be between 0 and 1000")
		return
	}
	wl, err := storage.Workloads.Get(ctx, s.store, ns, name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	old := wl.Spec.Replicas
	if old == replicas {
		writeJSON(w, http.StatusOK, wl)
		return
	}
	wl.Spec.Replicas = replicas
	if err := storage.Workloads.Update(ctx, s.store, wl); err != nil {
		writeStorageError(w, err)
		return
	}
	actor := principalFrom(r).Name
	setAudit(r, ns, name, fmt.Sprintf("workload scaled from %d to %d replicas", old, replicas))
	s.emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "WorkloadScaled", Severity: v1.SeverityInfo, Source: "api", Actor: actor,
		Message: fmt.Sprintf("workload %s/%s scaled from %d to %d replicas by %s", ns, name, old, replicas, actor), Kind: v1.KindWorkload, Namespace: ns, Name: name})
	writeJSON(w, http.StatusOK, wl)
}

func (s *Server) handleScaleWorkload(w http.ResponseWriter, r *http.Request) {
	var req scaleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if req.Replicas == nil {
		writeError(w, http.StatusBadRequest, "BadRequest", "replicas is required")
		return
	}
	s.scaleWorkload(w, r, r.PathValue("namespace"), r.PathValue("name"), *req.Replicas)
}

func (s *Server) handlePatchWorkload(w http.ResponseWriter, r *http.Request) {
	var req scaleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if req.Replicas == nil {
		writeError(w, http.StatusBadRequest, "BadRequest", "only spec.replicas can be patched; send {\"replicas\": N} or use PUT for full spec changes")
		return
	}
	s.scaleWorkload(w, r, r.PathValue("namespace"), r.PathValue("name"), *req.Replicas)
}

func (s *Server) handleDeleteWorkload(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	if _, err := storage.Workloads.Delete(ctx, s.store, ns, name); err != nil {
		writeStorageError(w, err)
		return
	}
	// Remove allocations right away so agents stop the workload on their next
	// heartbeat. The GC controller also cleans up orphans.
	allocs, _ := storage.Allocations.List(ctx, s.store, ns)
	removed := 0
	for _, a := range allocs {
		if a.Spec.Workload != name {
			continue
		}
		if _, err := storage.Allocations.Delete(ctx, s.store, ns, a.Metadata.Name); err == nil {
			removed++
		}
	}
	actor := principalFrom(r).Name
	setAudit(r, ns, name, fmt.Sprintf("workload deleted (%d allocations removed)", removed))
	s.emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "WorkloadDeleted", Severity: v1.SeverityInfo, Source: "api", Actor: actor,
		Message: fmt.Sprintf("workload %s/%s deleted by %s (%d allocations removed)", ns, name, actor, removed), Kind: v1.KindWorkload, Namespace: ns, Name: name})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": name, "allocationsRemoved": removed})
}

// --- Logs ---

func (s *Server) logFilterFromQuery(r *http.Request) storage.LogFilter {
	q := r.URL.Query()
	return storage.LogFilter{
		Allocation: q.Get("allocation"), Workload: q.Get("workload"), Namespace: q.Get("namespace"),
		Node: q.Get("node"), Tail: queryInt(r, "tail", 0), Limit: queryInt(r, "limit", 500),
		AfterID: int64(queryInt(r, "afterId", 0)),
	}
}

func (s *Server) handleWorkloadLogs(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	ctx := r.Context()
	if _, err := storage.Workloads.Get(ctx, s.store, ns, name); err != nil {
		writeStorageError(w, err)
		return
	}
	f := storage.LogFilter{Workload: name, Namespace: ns, Tail: queryInt(r, "tail", 200), AfterID: int64(queryInt(r, "afterId", 0)), Limit: queryInt(r, "limit", 1000)}
	if rep := r.URL.Query().Get("replica"); rep != "" {
		// Filter by allocation name suffix "-<replica>" when requested.
		f.Workload = ""
		f.Namespace = ""
	}
	if r.URL.Query().Get("follow") == "1" {
		s.streamLogs(w, r, f)
		return
	}
	lines, err := s.store.GetLogs(ctx, f)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": lines})
}

func (s *Server) handleAllocationLogs(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	f := storage.LogFilter{Allocation: name, Tail: queryInt(r, "tail", 200), AfterID: int64(queryInt(r, "afterId", 0)), Limit: queryInt(r, "limit", 1000)}
	if r.URL.Query().Get("follow") == "1" {
		s.streamLogs(w, r, f)
		return
	}
	lines, err := s.store.GetLogs(r.Context(), f)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"allocation": name, "namespace": ns, "items": lines})
}

func (s *Server) handleQueryLogs(w http.ResponseWriter, r *http.Request) {
	f := s.logFilterFromQuery(r)
	if f.Workload != "" && f.Namespace == "" {
		f.Namespace = v1.DefaultNamespace
	}
	if f.Tail == 0 {
		f.Tail = 200
	}
	lines, err := s.store.GetLogs(r.Context(), f)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": lines})
}

func (s *Server) handleStreamLogs(w http.ResponseWriter, r *http.Request) {
	f := s.logFilterFromQuery(r)
	if f.Workload != "" && f.Namespace == "" {
		f.Namespace = v1.DefaultNamespace
	}
	if f.Tail == 0 {
		f.Tail = 100
	}
	s.streamLogs(w, r, f)
}

// streamLogs streams log lines as newline-delimited JSON. It sends the
// initial tail, then new lines as they arrive (via store notifications with a
// polling fallback). Streams end when the client disconnects, the server
// shuts down, or after 30 minutes.
func (s *Server) streamLogs(w http.ResponseWriter, r *http.Request, f storage.LogFilter) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "InternalError", "streaming is not supported by this connection")
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	enc := json.NewEncoder(w)
	ctx := r.Context()
	deadline := time.Now().Add(30 * time.Minute)
	lastID := f.AfterID
	send := func(lines []v1.LogLine) bool {
		for _, l := range lines {
			if l.ID > lastID {
				lastID = l.ID
			}
			if err := enc.Encode(l); err != nil {
				return false
			}
		}
		if len(lines) > 0 {
			flusher.Flush()
		}
		return true
	}
	// Initial batch.
	initial := f
	initial.AfterID = f.AfterID
	if f.AfterID == 0 && f.Tail > 0 {
		initial.Tail = f.Tail
		initial.Limit = f.Tail
	} else {
		initial.Tail = 0
	}
	lines, err := s.store.GetLogs(ctx, initial)
	if err != nil {
		return
	}
	if !send(lines) {
		return
	}
	notify := s.store.Notify()
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		follow := storage.LogFilter{Allocation: f.Allocation, Workload: f.Workload, Namespace: f.Namespace, Node: f.Node, AfterID: lastID, Limit: 500}
		batch, err := s.store.GetLogs(ctx, follow)
		if err != nil {
			return
		}
		if len(batch) > 0 {
			if !send(batch) {
				return
			}
			continue
		}
		if time.Now().After(deadline) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-notify:
		case <-ticker.C:
		}
	}
}

// --- Allocations ---

func (s *Server) handleListAllocations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := storage.Allocations.List(r.Context(), s.store, q.Get("namespace"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	out := make([]*v1.Allocation, 0, len(list))
	for _, a := range list {
		if node := q.Get("node"); node != "" && a.Spec.Node != node {
			continue
		}
		if wl := q.Get("workload"); wl != "" && a.Spec.Workload != wl {
			continue
		}
		if phase := q.Get("phase"); phase != "" && a.Status.Phase != phase {
			continue
		}
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Spec.Workload != out[j].Spec.Workload {
			return out[i].Spec.Workload < out[j].Spec.Workload
		}
		return out[i].Spec.Replica < out[j].Spec.Replica
	})
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleGetAllocation(w http.ResponseWriter, r *http.Request) {
	a, err := storage.Allocations.Get(r.Context(), s.store, r.PathValue("namespace"), r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) handleAllocationDiagnosis(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a, err := storage.Allocations.Get(ctx, s.store, r.PathValue("namespace"), r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	var node *v1.Node
	if a.Spec.Node != "" {
		node, _ = storage.Nodes.Get(ctx, s.store, "", a.Spec.Node)
	}
	hyps := intelligence.DiagnoseAllocationFailure(a, node, time.Now())
	writeJSON(w, http.StatusOK, map[string]any{
		"allocation": a.Metadata.Name, "namespace": a.Metadata.Namespace, "phase": a.Status.Phase,
		"failureReason": a.Status.FailureReason, "hypotheses": hyps,
		"uncertainty": "Hypotheses are estimates from failure reasons, exit codes and node state; they are not confirmed root causes.",
	})
}

// --- Events ---

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := storage.EventFilter{
		Kind: q.Get("kind"), Namespace: q.Get("namespace"), Name: q.Get("name"), Severity: q.Get("severity"),
		Limit: queryInt(r, "limit", 200),
	}
	if v := q.Get("sinceSeconds"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			f.Since = time.Now().Add(-time.Duration(n) * time.Second)
		}
	}
	events, err := s.store.ListEvents(r.Context(), f)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": events})
}

func (s *Server) handleWorkloadRisk(w http.ResponseWriter, r *http.Request) {
	report, err := s.intel.Risk(r.Context(), r.PathValue("namespace"), r.PathValue("name"))
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NotFound", "workload not found")
		return
	}
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleWorkloadIncident(w http.ResponseWriter, r *http.Request) {
	sum, err := s.intel.Incident(r.Context(), r.PathValue("namespace"), r.PathValue("name"))
	if errors.Is(err, storage.ErrNotFound) {
		writeError(w, http.StatusNotFound, "NotFound", "workload not found")
		return
	}
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}
