package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/auth"
	"github.com/Mujtaba2598/Bowline/internal/storage"
	"github.com/Mujtaba2598/Bowline/pkg/validation"
	"github.com/Mujtaba2598/Bowline/pkg/version"
)

// --- Health and version ---

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (s *Server) handleReadyz(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rev, err := s.store.Revision(ctx)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "not ready", "storage": "unavailable"})
		return
	}
	body := map[string]any{"status": "ready", "storage": "ok", "revision": rev}
	if s.cfg.EnableControllers {
		unhealthy := []string{}
		for _, st := range s.ctlManager.Status() {
			if !st.Healthy {
				unhealthy = append(unhealthy, st.Name)
			}
		}
		body["controllers"] = map[string]any{"enabled": true, "unhealthy": unhealthy}
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, version.Get())
}

// --- Authentication ---

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type userView struct {
	v1.User
	Roles []string `json:"roles"`
}

func (s *Server) rolesForUser(ctx context.Context, name string) []string {
	bindings, err := storage.RoleBindings.List(ctx, s.store, "")
	if err != nil {
		return nil
	}
	set := map[string]bool{}
	for _, b := range bindings {
		for _, sub := range b.Spec.Subjects {
			if sub.Kind == "User" && sub.Name == name {
				set[b.Spec.RoleRef.Name] = true
			}
		}
	}
	out := make([]string, 0, len(set))
	for r := range set {
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

func sanitizeUser(u *v1.User) *v1.User {
	cp := *u
	cp.Spec.PasswordHash = ""
	return &cp
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if req.Username == "" || req.Password == "" {
		writeError(w, http.StatusBadRequest, "BadRequest", "username and password are required")
		return
	}
	ctx := r.Context()
	user, err := storage.Users.Get(ctx, s.store, "", req.Username)
	if err != nil {
		if errors.Is(err, storage.ErrNotFound) {
			// Run one bcrypt comparison to keep timing similar for unknown users.
			_ = auth.VerifyPassword("$2a$10$7EqJtq98hPqEX7fNZaFWoOa2h0qK8eG7Qq0pQ3oQ0m1oQ9cG0xW9e", req.Password)
			s.auditEvent(r, &principal{Type: "anonymous", Name: req.Username}, "auth", "login", http.StatusUnauthorized, "", req.Username, "unknown user")
			writeError(w, http.StatusUnauthorized, "InvalidCredentials", "invalid username or password")
			return
		}
		writeStorageError(w, err)
		return
	}
	if user.Spec.Disabled || !auth.VerifyPassword(user.Spec.PasswordHash, req.Password) {
		s.auditEvent(r, &principal{Type: "user", Name: req.Username}, "auth", "login", http.StatusUnauthorized, "", req.Username, "invalid credentials")
		writeError(w, http.StatusUnauthorized, "InvalidCredentials", "invalid username or password")
		return
	}
	now := time.Now().UTC()
	token, expiry, err := s.tokens.Issue(user.Metadata.Name, user.Metadata.UID, "user", now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "InternalError", "could not issue token")
		return
	}
	user.Status.LastLoginAt = &now
	if err := storage.Users.Update(ctx, s.store, user); err != nil && !errors.Is(err, storage.ErrConflict) {
		s.log.Warn("failed to record login time", "user", user.Metadata.Name, "error", err)
	}
	s.auditEvent(r, &principal{Type: "user", Name: user.Metadata.Name}, "auth", "login", http.StatusOK, "", user.Metadata.Name, "login succeeded")
	writeJSON(w, http.StatusOK, map[string]any{
		"token":     token,
		"expiresAt": expiry,
		"user": map[string]any{
			"name":        user.Metadata.Name,
			"displayName": user.Spec.DisplayName,
			"roles":       s.rolesForUser(ctx, user.Metadata.Name),
		},
	})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	p := principalFrom(r)
	perms := map[string][]string{}
	for _, rule := range p.Rules {
		for _, res := range rule.Resources {
			perms[res] = append(perms[res], rule.Verbs...)
		}
	}
	body := map[string]any{"user": map[string]any{"name": p.Name, "type": p.Type, "roles": p.Roles}, "permissions": perms, "serverTime": time.Now().UTC()}
	if p.Type == "user" {
		if u, err := storage.Users.Get(r.Context(), s.store, "", p.Name); err == nil {
			body["user"] = map[string]any{"name": u.Metadata.Name, "displayName": u.Spec.DisplayName, "roles": p.Roles}
		}
	}
	writeJSON(w, http.StatusOK, body)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	setAudit(r, "", "", "logout")
	w.WriteHeader(http.StatusNoContent)
}

// --- Discovery ---

type resourceInfo struct {
	Name       string   `json:"name"`
	Kind       string   `json:"kind"`
	Namespaced bool     `json:"namespaced"`
	Verbs      []string `json:"verbs"`
}

func (s *Server) handleDiscovery(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"apiVersion": v1.APIVersion,
		"serverTime": time.Now().UTC(),
		"version":    version.Get(),
		"auth": map[string]any{
			"tokenEndpoint": "/api/v1/auth/login",
			"header":        "Authorization: Bearer <token>",
			"agentHeaders":  []string{"X-Bowline-Node: <node-name>", "Authorization: Bearer <node-credential>"},
		},
		"resources": []resourceInfo{
			{Name: "clusters", Kind: v1.KindCluster, Verbs: []string{"get", "list", "watch", "create", "update", "delete"}},
			{Name: "nodes", Kind: v1.KindNode, Verbs: []string{"get", "list", "watch", "update", "delete"}},
			{Name: "workloads", Kind: v1.KindWorkload, Namespaced: true, Verbs: []string{"get", "list", "watch", "create", "update", "patch", "delete"}},
			{Name: "allocations", Kind: v1.KindAllocation, Namespaced: true, Verbs: []string{"get", "list", "watch"}},
			{Name: "schedulerdecisions", Kind: v1.KindSchedulerDecision, Namespaced: true, Verbs: []string{"get", "list"}},
			{Name: "recommendations", Kind: v1.KindRecommendation, Namespaced: true, Verbs: []string{"get", "list", "update"}},
			{Name: "automationpolicies", Kind: v1.KindAutomationPolicy, Namespaced: true, Verbs: []string{"get", "list", "create", "update", "delete"}},
			{Name: "automationactions", Kind: v1.KindAutomationAction, Namespaced: true, Verbs: []string{"get", "list"}},
			{Name: "approvals", Kind: v1.KindApproval, Namespaced: true, Verbs: []string{"get", "list", "update"}},
			{Name: "secrets", Kind: v1.KindSecret, Namespaced: true, Verbs: []string{"get", "list", "create", "update", "delete"}},
			{Name: "events", Kind: v1.KindEvent, Verbs: []string{"get", "list", "watch"}},
			{Name: "logs", Kind: "WorkloadLog", Namespaced: true, Verbs: []string{"get", "watch"}},
			{Name: "users", Kind: v1.KindUser, Verbs: []string{"get", "list", "create", "update", "delete"}},
			{Name: "roles", Kind: v1.KindRole, Verbs: []string{"get", "list", "create", "update", "delete"}},
			{Name: "rolebindings", Kind: v1.KindRoleBinding, Verbs: []string{"get", "list", "create", "update", "delete"}},
			{Name: "audit", Kind: "AuditRecord", Verbs: []string{"get", "list"}},
		},
		"routes": s.routes,
	})
}

func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	paths := map[string]map[string]any{}
	for _, rt := range s.routes {
		if !strings.HasPrefix(rt.Pattern, "/api/") || rt.Pattern == "/api/v1" {
			continue
		}
		path := strings.TrimSuffix(rt.Pattern, "/")
		item := paths[path]
		if item == nil {
			item = map[string]any{}
			paths[path] = item
		}
		method := strings.ToLower(rt.Method)
		op := map[string]any{
			"summary":     rt.Summary,
			"operationId": method + strings.NewReplacer("/", "_", "{", "", "}", "", "-", "_").Replace(rt.Pattern),
			"tags":        []string{strings.TrimPrefix(strings.Split(strings.TrimPrefix(rt.Pattern, "/api/v1/"), "/")[0], "{")},
		}
		if rt.Auth == "user" {
			op["security"] = []map[string][]string{{"bearerAuth": {}}}
			op["x-bowline-rbac"] = map[string]string{"resource": rt.Resource, "verb": rt.Verb}
		}
		if rt.Auth == "agent" {
			op["security"] = []map[string][]string{{"agentHeaders": {}}}
		}
		op["responses"] = map[string]any{
			"200": map[string]any{"description": "Success"},
			"400": map[string]any{"description": "Invalid input"},
			"401": map[string]any{"description": "Unauthenticated"},
			"403": map[string]any{"description": "Forbidden"},
			"404": map[string]any{"description": "Not found"},
			"409": map[string]any{"description": "Conflict"},
		}
		item[method] = op
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":       "Bowline API",
			"version":     v1.APIVersion,
			"description": "Versioned REST API for the Bowline infrastructure orchestration platform. Full documentation is in docs/API.md. Resource types are defined in api/v1.",
		},
		"servers": []map[string]string{{"url": "/"}},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearerAuth":   map[string]any{"type": "http", "scheme": "bearer", "bearerFormat": "JWT"},
				"agentHeaders": map[string]any{"type": "apiKey", "in": "header", "name": "X-Bowline-Node", "description": "Agent node name plus Authorization: Bearer <node credential>; requires a verified client certificate when mTLS is configured."},
			},
		},
		"paths": paths,
	})
}

// --- Access management: users ---

type createUserRequest struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Password    string `json:"password"`
	Role        string `json:"role"`
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	users, err := storage.Users.List(ctx, s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	out := make([]userView, 0, len(users))
	for _, u := range users {
		out = append(out, userView{User: *sanitizeUser(u), Roles: s.rolesForUser(ctx, u.Metadata.Name)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if fe := validation.ValidateName("name", req.Name); fe != nil {
		writeError(w, http.StatusUnprocessableEntity, "InvalidUser", fe.Message, fe)
		return
	}
	if len(req.Password) < 8 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidUser", "password must be at least 8 characters")
		return
	}
	ctx := r.Context()
	if req.Role != "" {
		if _, err := storage.Roles.Get(ctx, s.store, "", req.Role); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "InvalidUser", fmt.Sprintf("role %q does not exist", req.Role))
			return
		}
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "InternalError", "could not hash password")
		return
	}
	display := req.DisplayName
	if display == "" {
		display = req.Name
	}
	u := &v1.User{
		TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindUser},
		Metadata: v1.ObjectMeta{Name: req.Name},
		Spec:     v1.UserSpec{DisplayName: display, PasswordHash: hash},
	}
	if err := storage.Users.Create(ctx, s.store, u); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, "", req.Name, "user created")
	if req.Role != "" {
		b := &v1.RoleBinding{
			TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindRoleBinding},
			Metadata: v1.ObjectMeta{Name: req.Name + "-" + req.Role},
			Spec:     v1.RoleBindingSpec{Subjects: []v1.Subject{{Kind: "User", Name: req.Name}}, RoleRef: v1.RoleRef{Kind: "Role", Name: req.Role}},
		}
		if err := storage.RoleBindings.Create(ctx, s.store, b); err != nil && !errors.Is(err, storage.ErrAlreadyExists) {
			writeStorageError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusCreated, userView{User: *sanitizeUser(u), Roles: s.rolesForUser(ctx, u.Metadata.Name)})
}

func (s *Server) handleGetUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	u, err := storage.Users.Get(ctx, s.store, "", r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, userView{User: *sanitizeUser(u), Roles: s.rolesForUser(ctx, u.Metadata.Name)})
}

type updateUserRequest struct {
	DisplayName *string `json:"displayName,omitempty"`
	Password    *string `json:"password,omitempty"`
	Disabled    *bool   `json:"disabled,omitempty"`
}

func (s *Server) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	var req updateUserRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	ctx := r.Context()
	name := r.PathValue("name")
	u, err := storage.Users.Get(ctx, s.store, "", name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	if req.DisplayName != nil {
		u.Spec.DisplayName = *req.DisplayName
	}
	if req.Password != nil {
		hash, err := auth.HashPassword(*req.Password)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "InvalidUser", err.Error())
			return
		}
		u.Spec.PasswordHash = hash
	}
	if req.Disabled != nil {
		if *req.Disabled {
			p := principalFrom(r)
			if p != nil && p.Name == name {
				writeError(w, http.StatusUnprocessableEntity, "InvalidUser", "you cannot disable your own user")
				return
			}
			if ok, _ := s.isLastClusterAdmin(ctx, name); ok {
				writeError(w, http.StatusConflict, "Conflict", "cannot disable the last enabled cluster-admin user")
				return
			}
		}
		u.Spec.Disabled = *req.Disabled
	}
	if err := storage.Users.Update(ctx, s.store, u); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, "", name, "user updated")
	writeJSON(w, http.StatusOK, userView{User: *sanitizeUser(u), Roles: s.rolesForUser(ctx, name)})
}

// isLastClusterAdmin reports whether name is the only enabled user bound to
// cluster-admin.
func (s *Server) isLastClusterAdmin(ctx context.Context, name string) (bool, error) {
	bindings, err := storage.RoleBindings.List(ctx, s.store, "")
	if err != nil {
		return false, err
	}
	admins := map[string]bool{}
	for _, b := range bindings {
		if b.Spec.RoleRef.Name != "cluster-admin" {
			continue
		}
		for _, sub := range b.Spec.Subjects {
			if sub.Kind == "User" {
				admins[sub.Name] = true
			}
		}
	}
	if !admins[name] {
		return false, nil
	}
	delete(admins, name)
	users, err := storage.Users.List(ctx, s.store, "")
	if err != nil {
		return false, err
	}
	for _, u := range users {
		if admins[u.Metadata.Name] && !u.Spec.Disabled {
			return false, nil
		}
	}
	return true, nil
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := r.PathValue("name")
	p := principalFrom(r)
	if p != nil && p.Name == name {
		writeError(w, http.StatusUnprocessableEntity, "InvalidUser", "you cannot delete your own user")
		return
	}
	u, err := storage.Users.Get(ctx, s.store, "", name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	if !u.Spec.Disabled {
		if last, _ := s.isLastClusterAdmin(ctx, name); last {
			writeError(w, http.StatusConflict, "Conflict", "cannot delete the last enabled cluster-admin user")
			return
		}
	}
	if _, err := storage.Users.Delete(ctx, s.store, "", name); err != nil {
		writeStorageError(w, err)
		return
	}
	bindings, _ := storage.RoleBindings.List(ctx, s.store, "")
	for _, b := range bindings {
		only := len(b.Spec.Subjects) > 0
		for _, sub := range b.Spec.Subjects {
			if sub.Kind != "User" || sub.Name != name {
				only = false
			}
		}
		if only && b.Metadata.Name != "admin" {
			_, _ = storage.RoleBindings.Delete(ctx, s.store, "", b.Metadata.Name)
		}
	}
	setAudit(r, "", name, "user deleted")
	w.WriteHeader(http.StatusNoContent)
}

// --- Roles ---

func (s *Server) handleListRoles(w http.ResponseWriter, r *http.Request) {
	roles, err := storage.Roles.List(r.Context(), s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": roles})
}

func (s *Server) handleCreateRole(w http.ResponseWriter, r *http.Request) {
	var role v1.Role
	if err := decodeJSON(r, &role); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if fe := validation.ValidateName("metadata.name", role.Metadata.Name); fe != nil {
		writeError(w, http.StatusUnprocessableEntity, "InvalidRole", fe.Message, fe)
		return
	}
	if ferrs := validation.ValidateRole(&role.Spec); len(ferrs) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidRole", "role validation failed", ferrs)
		return
	}
	role.TypeMeta = v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindRole}
	role.Metadata.Namespace = ""
	role.Metadata.ResourceVersion = 0
	if err := storage.Roles.Create(r.Context(), s.store, &role); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, "", role.Metadata.Name, "role created")
	writeJSON(w, http.StatusCreated, &role)
}

func (s *Server) handleGetRole(w http.ResponseWriter, r *http.Request) {
	role, err := storage.Roles.Get(r.Context(), s.store, "", r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, role)
}

func (s *Server) handleUpdateRole(w http.ResponseWriter, r *http.Request) {
	var role v1.Role
	if err := decodeJSON(r, &role); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	ctx := r.Context()
	name := r.PathValue("name")
	cur, err := storage.Roles.Get(ctx, s.store, "", name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	if cur.Metadata.Labels["bowline.io/builtin"] == "true" {
		writeError(w, http.StatusConflict, "Conflict", "built-in roles cannot be modified; create a new role instead")
		return
	}
	if role.Metadata.ResourceVersion == 0 {
		writeError(w, http.StatusPreconditionRequired, "PreconditionRequired", "metadata.resourceVersion is required")
		return
	}
	if ferrs := validation.ValidateRole(&role.Spec); len(ferrs) > 0 {
		writeError(w, http.StatusUnprocessableEntity, "InvalidRole", "role validation failed", ferrs)
		return
	}
	cur.Spec = role.Spec
	cur.Metadata.Labels = role.Metadata.Labels
	cur.Metadata.Annotations = role.Metadata.Annotations
	cur.Metadata.ResourceVersion = role.Metadata.ResourceVersion
	if err := storage.Roles.Update(ctx, s.store, cur); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, "", name, "role updated")
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDeleteRole(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := r.PathValue("name")
	cur, err := storage.Roles.Get(ctx, s.store, "", name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	if cur.Metadata.Labels["bowline.io/builtin"] == "true" {
		writeError(w, http.StatusConflict, "Conflict", "built-in roles cannot be deleted")
		return
	}
	bindings, _ := storage.RoleBindings.List(ctx, s.store, "")
	for _, b := range bindings {
		if b.Spec.RoleRef.Name == name {
			writeError(w, http.StatusConflict, "Conflict", fmt.Sprintf("role %q is still referenced by role binding %q", name, b.Metadata.Name))
			return
		}
	}
	if _, err := storage.Roles.Delete(ctx, s.store, "", name); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, "", name, "role deleted")
	w.WriteHeader(http.StatusNoContent)
}

// --- RoleBindings ---

func (s *Server) validateRoleBinding(ctx context.Context, b *v1.RoleBinding) (int, string, string, any) {
	if fe := validation.ValidateName("metadata.name", b.Metadata.Name); fe != nil {
		return http.StatusUnprocessableEntity, "InvalidRoleBinding", fe.Message, fe
	}
	if len(b.Spec.Subjects) == 0 {
		return http.StatusUnprocessableEntity, "InvalidRoleBinding", "spec.subjects must not be empty", nil
	}
	if b.Spec.RoleRef.Kind != "Role" || b.Spec.RoleRef.Name == "" {
		return http.StatusUnprocessableEntity, "InvalidRoleBinding", "spec.roleRef must reference a Role", nil
	}
	if _, err := storage.Roles.Get(ctx, s.store, "", b.Spec.RoleRef.Name); err != nil {
		return http.StatusUnprocessableEntity, "InvalidRoleBinding", fmt.Sprintf("role %q does not exist", b.Spec.RoleRef.Name), nil
	}
	for _, sub := range b.Spec.Subjects {
		if sub.Kind != "User" {
			return http.StatusUnprocessableEntity, "InvalidRoleBinding", "subject kind must be User", nil
		}
		if _, err := storage.Users.Get(ctx, s.store, "", sub.Name); err != nil {
			return http.StatusUnprocessableEntity, "InvalidRoleBinding", fmt.Sprintf("user %q does not exist", sub.Name), nil
		}
	}
	return 0, "", "", nil
}

func (s *Server) handleListRoleBindings(w http.ResponseWriter, r *http.Request) {
	list, err := storage.RoleBindings.List(r.Context(), s.store, "")
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (s *Server) handleCreateRoleBinding(w http.ResponseWriter, r *http.Request) {
	var b v1.RoleBinding
	if err := decodeJSON(r, &b); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	ctx := r.Context()
	if status, code, msg, details := s.validateRoleBinding(ctx, &b); status != 0 {
		writeError(w, status, code, msg, details)
		return
	}
	b.TypeMeta = v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindRoleBinding}
	b.Metadata.Namespace = ""
	b.Metadata.ResourceVersion = 0
	if err := storage.RoleBindings.Create(ctx, s.store, &b); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, "", b.Metadata.Name, "role binding created")
	writeJSON(w, http.StatusCreated, &b)
}

func (s *Server) handleGetRoleBinding(w http.ResponseWriter, r *http.Request) {
	b, err := storage.RoleBindings.Get(r.Context(), s.store, "", r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (s *Server) handleUpdateRoleBinding(w http.ResponseWriter, r *http.Request) {
	var b v1.RoleBinding
	if err := decodeJSON(r, &b); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	ctx := r.Context()
	name := r.PathValue("name")
	cur, err := storage.RoleBindings.Get(ctx, s.store, "", name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	if name == "admin" {
		writeError(w, http.StatusConflict, "Conflict", "the built-in admin role binding cannot be modified")
		return
	}
	if b.Metadata.ResourceVersion == 0 {
		writeError(w, http.StatusPreconditionRequired, "PreconditionRequired", "metadata.resourceVersion is required")
		return
	}
	b.Metadata.Name = name
	if status, code, msg, details := s.validateRoleBinding(ctx, &b); status != 0 {
		writeError(w, status, code, msg, details)
		return
	}
	cur.Spec = b.Spec
	cur.Metadata.ResourceVersion = b.Metadata.ResourceVersion
	if err := storage.RoleBindings.Update(ctx, s.store, cur); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, "", name, "role binding updated")
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) handleDeleteRoleBinding(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	name := r.PathValue("name")
	if name == "admin" {
		writeError(w, http.StatusConflict, "Conflict", "the built-in admin role binding cannot be deleted")
		return
	}
	if _, err := storage.RoleBindings.Delete(ctx, s.store, "", name); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, "", name, "role binding deleted")
	w.WriteHeader(http.StatusNoContent)
}

// --- Audit ---

func (s *Server) handleListAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := storage.AuditFilter{Actor: q.Get("actor"), Resource: q.Get("resource"), Verb: q.Get("verb")}
	if v := q.Get("limit"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			f.Limit = n
		}
	}
	if v := q.Get("sinceSeconds"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			f.Since = time.Now().Add(-time.Duration(n) * time.Second)
		}
	}
	records, err := s.store.ListAudit(r.Context(), f)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": records})
}

// --- Join token ---

func (s *Server) getJoinToken() string {
	s.joinMu.RLock()
	defer s.joinMu.RUnlock()
	return s.joinToken
}

func (s *Server) handleGetJoinToken(w http.ResponseWriter, r *http.Request) {
	clusterName := r.PathValue("name")
	ctx := r.Context()
	if _, err := storage.Clusters.Get(ctx, s.store, "", clusterName); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, "", clusterName, "join token read")
	token := s.getJoinToken()
	host := s.cfg.ListenAddr
	if host == "" || strings.HasPrefix(host, ":") {
		host = "http://localhost" + host
	}
	if s.cfg.TLSCertFile != "" && !strings.HasPrefix(host, "https://") && !strings.HasPrefix(host, "http://") {
		host = "https://" + host
	} else if !strings.HasPrefix(host, "http://") && !strings.HasPrefix(host, "https://") {
		host = "http://" + host
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cluster":      clusterName,
		"token":        token,
		"agentCommand": fmt.Sprintf("bowline-agent --server %s --token %s --name <node-name>", host, token),
		"note":         "Store this token as a secret. Rotate it if it leaks. Existing agents use their own node credentials and are not affected by rotation.",
	})
}

func (s *Server) handleRotateJoinToken(w http.ResponseWriter, r *http.Request) {
	token, err := randomHex(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "InternalError", "could not generate join token")
		return
	}
	path := filepath.Join(s.cfg.DataDir, "join-token")
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		writeError(w, http.StatusInternalServerError, "InternalError", "could not persist join token")
		return
	}
	s.joinMu.Lock()
	s.joinToken = token
	s.joinMu.Unlock()
	setAudit(r, "", "", "join token rotated")
	writeJSON(w, http.StatusOK, map[string]any{"token": token, "rotatedAt": time.Now().UTC()})
}

// --- Secrets ---

func sanitizeSecret(sec *v1.Secret) *v1.Secret {
	cp := *sec
	cp.Spec.Ciphertext = ""
	cp.Spec.Keys = append([]string(nil), sec.Spec.Keys...)
	sort.Strings(cp.Spec.Keys)
	return &cp
}

type createSecretRequest struct {
	Name      string            `json:"name"`
	Namespace string            `json:"namespace,omitempty"`
	Type      string            `json:"type,omitempty"`
	Data      map[string]string `json:"data"`
}

func validateSecretData(data map[string]string) error {
	if len(data) == 0 {
		return errors.New("data must contain at least one key")
	}
	for k, v := range data {
		if k == "" || len(k) > 253 {
			return fmt.Errorf("invalid secret key %q", k)
		}
		if len(v) > 64*1024 {
			return fmt.Errorf("secret value for key %q is larger than 64 KiB", k)
		}
	}
	return nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (s *Server) handleListSecrets(w http.ResponseWriter, r *http.Request) {
	list, err := storage.Secrets.List(r.Context(), s.store, r.URL.Query().Get("namespace"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	out := make([]*v1.Secret, 0, len(list))
	for _, sec := range list {
		out = append(out, sanitizeSecret(sec))
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *Server) handleCreateSecret(w http.ResponseWriter, r *http.Request) {
	var req createSecretRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if fe := validation.ValidateName("name", req.Name); fe != nil {
		writeError(w, http.StatusUnprocessableEntity, "InvalidSecret", fe.Message, fe)
		return
	}
	if req.Namespace == "" {
		req.Namespace = v1.DefaultNamespace
	}
	if fe := validation.ValidateName("namespace", req.Namespace); fe != nil {
		writeError(w, http.StatusUnprocessableEntity, "InvalidSecret", fe.Message, fe)
		return
	}
	if err := validateSecretData(req.Data); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "InvalidSecret", err.Error())
		return
	}
	ct, err := s.secrets.Encrypt(req.Data)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "InternalError", "could not encrypt secret")
		return
	}
	sec := &v1.Secret{
		TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindSecret},
		Metadata: v1.ObjectMeta{Name: req.Name, Namespace: req.Namespace},
		Spec:     v1.SecretSpec{Type: req.Type, Keys: sortedKeys(req.Data), Ciphertext: ct},
	}
	if err := storage.Secrets.Create(r.Context(), s.store, sec); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, req.Namespace, req.Name, fmt.Sprintf("secret created with keys %s", strings.Join(sec.Spec.Keys, ",")))
	writeJSON(w, http.StatusCreated, sanitizeSecret(sec))
}

func (s *Server) handleGetSecret(w http.ResponseWriter, r *http.Request) {
	sec, err := storage.Secrets.Get(r.Context(), s.store, r.PathValue("namespace"), r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, sec.Metadata.Namespace, sec.Metadata.Name, "secret metadata read")
	writeJSON(w, http.StatusOK, sanitizeSecret(sec))
}

type updateSecretRequest struct {
	Data            map[string]string `json:"data"`
	ResourceVersion int64             `json:"resourceVersion"`
}

func (s *Server) handleUpdateSecret(w http.ResponseWriter, r *http.Request) {
	var req updateSecretRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "BadRequest", err.Error())
		return
	}
	if err := validateSecretData(req.Data); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "InvalidSecret", err.Error())
		return
	}
	if req.ResourceVersion == 0 {
		writeError(w, http.StatusPreconditionRequired, "PreconditionRequired", "resourceVersion is required")
		return
	}
	ctx := r.Context()
	sec, err := storage.Secrets.Get(ctx, s.store, r.PathValue("namespace"), r.PathValue("name"))
	if err != nil {
		writeStorageError(w, err)
		return
	}
	ct, err := s.secrets.Encrypt(req.Data)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "InternalError", "could not encrypt secret")
		return
	}
	sec.Spec.Ciphertext = ct
	sec.Spec.Keys = sortedKeys(req.Data)
	sec.Metadata.ResourceVersion = req.ResourceVersion
	if err := storage.Secrets.Update(ctx, s.store, sec); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, sec.Metadata.Namespace, sec.Metadata.Name, "secret data replaced")
	writeJSON(w, http.StatusOK, sanitizeSecret(sec))
}

func (s *Server) handleDeleteSecret(w http.ResponseWriter, r *http.Request) {
	ns, name := r.PathValue("namespace"), r.PathValue("name")
	if _, err := storage.Secrets.Delete(r.Context(), s.store, ns, name); err != nil {
		writeStorageError(w, err)
		return
	}
	setAudit(r, ns, name, "secret deleted")
	w.WriteHeader(http.StatusNoContent)
}

// ensure json import is used for helper types.
var _ = json.Marshal

func (s *Server) handleAgentGetSecret(w http.ResponseWriter, r *http.Request) {
	ns := r.PathValue("namespace")
	name := r.PathValue("secret")
	if ns == "" {
		ns = v1.DefaultNamespace
	}
	sec, err := storage.Secrets.Get(r.Context(), s.store, ns, name)
	if err != nil {
		writeStorageError(w, err)
		return
	}
	data, err := s.secrets.Decrypt(sec.Spec.Ciphertext)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "InternalError", "could not decrypt secret")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}
