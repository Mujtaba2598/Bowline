package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/storage"
	"github.com/Mujtaba2598/Bowline/pkg/validation"
)

// decodeOptionalJSON decodes a JSON body when present. An empty body leaves
// dst untouched.
func decodeOptionalJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return nil
	}
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, maxBodyBytes))
	if err != nil {
		return errors.New("could not read request body")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

// --- Policies ---

func (s *Server) handleListPolicies(w http.ResponseWriter, r *http.Request) {
	list, err := storage.AutomationPolicies.List(r.Context(), s.store, r.URL.Query().Get("namespace"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list, "health": s.automation.Health(r.Context())})
}

func (s *Server) handleGetPolicy(w http.ResponseWriter, r *http.Request) {
	p, err := storage.AutomationPolicies.Get(r.Context(), s.store, v1.DefaultNamespace, r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func defaultPolicyFields(spec *v1.AutomationPolicySpec) {
	if spec.FailureThreshold == 0 {
		spec.FailureThreshold = 3
	}
	if spec.ApprovalTTLMinutes == 0 {
		spec.ApprovalTTLMinutes = 60
	}
	if spec.Mode == "" {
		spec.Mode = v1.PolicyModeEnforce
	}
	if spec.AllowedActions == nil {
		spec.AllowedActions = []string{}
	}
}

func (s *Server) handleCreatePolicy(w http.ResponseWriter, r *http.Request) {
	var p v1.AutomationPolicy
	if err := decodeJSON(r, &p); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if fe := validation.ValidateName("metadata.name", p.Metadata.Name); fe != nil {
		writeError(w, http.StatusUnprocessableEntity, "InvalidPolicy", fe.Message, fe)
		return
	}
	defaultPolicyFields(&p.Spec)
	if ferrs := validation.ValidatePolicy(&p.Spec); len(ferrs) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidPolicy", "policy validation failed", ferrs)
		return
	}
	p.TypeMeta = v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindAutomationPolicy}
	p.Metadata.Namespace = v1.DefaultNamespace
	p.Metadata.ResourceVersion = 0
	p.Status = v1.AutomationPolicyStatus{}
	if err := storage.AutomationPolicies.Create(r.Context(), s.store, &p); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, v1.DefaultNamespace, p.Metadata.Name, "automation policy created")
	s.emit(r.Context(), &v1.Event{Type: v1.EventNormal, Reason: "PolicyChanged", Severity: v1.SeverityInfo, Source: "api", Actor: principalFrom(r).Name,
		Message: fmt.Sprintf("automation policy %s created (enabled=%v mode=%s)", p.Metadata.Name, p.Spec.Enabled, p.Spec.Mode), Kind: v1.KindAutomationPolicy, Namespace: v1.DefaultNamespace, Name: p.Metadata.Name})
	writeJSON(w, http.StatusCreated, &p)
}

func (s *Server) handleUpdatePolicy(w http.ResponseWriter, r *http.Request) {
	var in v1.AutomationPolicy
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	ctx := r.Context()
	name := r.PathValue("name")
	if in.Metadata.ResourceVersion == 0 {
		writeError(w, http.StatusPreconditionRequired, "PreconditionRequired", "metadata.resourceVersion is required for updates")
		return
	}
	defaultPolicyFields(&in.Spec)
	if ferrs := validation.ValidatePolicy(&in.Spec); len(ferrs) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidPolicy", "policy validation failed", ferrs)
		return
	}
	cur, err := storage.AutomationPolicies.Get(ctx, s.store, v1.DefaultNamespace, name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	cur.Spec = in.Spec
	cur.Metadata.Labels = in.Metadata.Labels
	cur.Metadata.Annotations = in.Metadata.Annotations
	cur.Metadata.ResourceVersion = in.Metadata.ResourceVersion
	if err := storage.AutomationPolicies.Update(ctx, s.store, cur); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, v1.DefaultNamespace, name, fmt.Sprintf("automation policy updated (enabled=%v mode=%s allowed=%s)", cur.Spec.Enabled, cur.Spec.Mode, strings.Join(cur.Spec.AllowedActions, ",")))
	s.emit(ctx, &v1.Event{Type: v1.EventNormal, Reason: "PolicyChanged", Severity: v1.SeverityInfo, Source: "api", Actor: principalFrom(r).Name,
		Message: fmt.Sprintf("automation policy %s updated by %s (enabled=%v mode=%s)", name, principalFrom(r).Name, cur.Spec.Enabled, cur.Spec.Mode), Kind: v1.KindAutomationPolicy, Namespace: v1.DefaultNamespace, Name: name})
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDeletePolicy(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := r.PathValue("name")
	if _, err := storage.AutomationPolicies.Delete(ctx, s.store, v1.DefaultNamespace, name); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, v1.DefaultNamespace, name, "automation policy deleted")
	s.emit(ctx, &v1.Event{Type: v1.EventWarning, Reason: "PolicyDeleted", Severity: v1.SeverityWarning, Source: "api", Actor: principalFrom(r).Name,
		Message: fmt.Sprintf("automation policy %s deleted by %s; autonomous operations stop until another enabled policy exists", name, principalFrom(r).Name), Kind: v1.KindAutomationPolicy, Namespace: v1.DefaultNamespace, Name: name})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": name})
}

// --- Actions ---

func (s *Server) handleListActions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := storage.AutomationActions.List(r.Context(), s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	out := make([]*v1.AutomationAction, 0, len(list))
	for _, a := range list {
		if st := q.Get("state"); st != "" && a.Status.State != st {
			continue
		}
		if act := q.Get("action"); act != "" && a.Spec.Action != act {
			continue
		}
		if target := q.Get("target"); target != "" && a.Spec.TargetName != target {
			continue
		}
		out = append(out, a)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Metadata.CreatedAt.After(out[j].Metadata.CreatedAt) })
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "health": s.automation.Health(r.Context())})
}

// --- Approvals ---

func (s *Server) handleListApprovals(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := storage.Approvals.List(r.Context(), s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	out := make([]*v1.Approval, 0, len(list))
	for _, ap := range list {
		if st := q.Get("state"); st != "" && ap.Status.State != st {
			continue
		}
		out = append(out, ap)
	}
	sort.SliceStable(out, func(i, j int) bool {
		pi := out[i].Status.State == v1.ApprovalPending
		pj := out[j].Status.State == v1.ApprovalPending
		if pi != pj {
			return pi
		}
		return out[i].Metadata.CreatedAt.After(out[j].Metadata.CreatedAt)
	})
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleGetApproval(w http.ResponseWriter, r *http.Request) {
	ap, err := storage.Approvals.Get(r.Context(), s.store, v1.DefaultNamespace, r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ap)
}

type decisionRequest struct {
	Reason string `json:"reason,omitempty"`
}

func (s *Server) handleApprove(w http.ResponseWriter, r *http.Request) {
	var req decisionRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	ctx := r.Context()
	name := r.PathValue("name")
	actor := principalFrom(r).Name
	ap, err := s.automation.Approve(ctx, v1.DefaultNamespace, name, actor, strings.TrimSpace(req.Reason))
	if err != nil {
		switch {
		case errors.Is(err, storage.ErrNotFound):
			writeStorageError(w, err)
		case ap != nil && ap.Status.State == v1.ApprovalFailed:
			setAudit(r, v1.DefaultNamespace, name, "approval approved but action failed: "+ap.Status.Result)
			writeJSON(w, http.StatusOK, ap)
		default:
			writeError(w, http.StatusConflict, "ApprovalNotApplied", err.Error())
		}
		return
	}
	setAudit(r, v1.DefaultNamespace, name, fmt.Sprintf("approval approved: %s", ap.Status.Result))
	writeJSON(w, http.StatusOK, ap)
}

func (s *Server) handleReject(w http.ResponseWriter, r *http.Request) {
	var req decisionRequest
	if err := decodeOptionalJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	ctx := r.Context()
	name := r.PathValue("name")
	actor := principalFrom(r).Name
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "rejected by operator"
	}
	ap, err := s.automation.Reject(ctx, v1.DefaultNamespace, name, actor, reason)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			writeStorageError(w, err)
			return
		}
		writeError(w, http.StatusConflict, "ApprovalNotApplied", err.Error())
		return
	}
	setAudit(r, v1.DefaultNamespace, name, "approval rejected: "+reason)
	writeJSON(w, http.StatusOK, ap)
}

func (s *Server) handleAutomationHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.automation.Health(r.Context()))
}

// ensure time import is used in this file (sorting helpers may reference it in
// future); referenced by defaultPolicyFields callers.
var _ = time.Now
