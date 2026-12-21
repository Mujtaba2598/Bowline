package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/auth"
	"github.com/Mujtaba2598/Bowline/internal/storage"
)

const maxBodyBytes = 4 << 20

type ctxKey string

const (
	ctxPrincipal ctxKey = "principal"
	ctxAudit     ctxKey = "audit"
	ctxRequestID ctxKey = "requestID"
	ctxTraceID   ctxKey = "traceID"
)

// routeInfo documents one API route for discovery.
type routeInfo struct {
	Method   string `json:"method"`
	Pattern  string `json:"pattern"`
	Summary  string `json:"summary"`
	Resource string `json:"resource,omitempty"`
	Verb     string `json:"verb,omitempty"`
	Auth     string `json:"auth"` // user | agent | public
}

// principal is the authenticated caller.
type principal struct {
	Type  string // user | agent
	Name  string
	Node  string
	Roles []string
	Rules []auth.PolicyRule
}

type auditInfo struct {
	namespace string
	name      string
	message   string
}

type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

type errorResponse struct {
	Error errorBody `json:"error"`
}

// writeJSON writes a JSON response.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

// writeError writes a structured API error.
func writeError(w http.ResponseWriter, status int, code, message string, details ...any) {
	body := errorBody{Code: code, Message: message}
	if len(details) > 0 {
		body.Details = details[0]
	}
	writeJSON(w, status, errorResponse{Error: body})
}

func writeStorageError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storage.ErrNotFound):
		writeError(w, http.StatusNotFound, "NotFound", "the requested resource does not exist")
	case errors.Is(err, storage.ErrAlreadyExists):
		writeError(w, http.StatusConflict, "AlreadyExists", "a resource with this name already exists")
	case errors.Is(err, storage.ErrConflict):
		writeError(w, http.StatusConflict, "Conflict", "the resource was modified by another request; read it again and retry")
	default:
		writeError(w, http.StatusInternalServerError, "InternalError", "internal storage error")
	}
}

// decodeJSON decodes a request body into dst. It rejects unknown fields to
// catch typos early and returns a clear error.
func decodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return errors.New("request body is required")
	}
	if r.ContentLength > maxBodyBytes {
		return fmt.Errorf("request body exceeds %d bytes", maxBodyBytes)
	}
	defer r.Body.Close()
	dec := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("request body must contain a single JSON value")
		}
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	return nil
}

func setAudit(r *http.Request, ns, name, message string) {
	if ai, ok := r.Context().Value(ctxAudit).(*auditInfo); ok && ai != nil {
		if ns != "" {
			ai.namespace = ns
		}
		if name != "" {
			ai.name = name
		}
		if message != "" {
			ai.message = message
		}
	}
}

func principalFrom(r *http.Request) *principal {
	if p, ok := r.Context().Value(ctxPrincipal).(*principal); ok {
		return p
	}
	return nil
}

func bearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if h == "" {
		return ""
	}
	parts := strings.SplitN(h, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// --- Rate limiting ---

type bucket struct {
	tokens float64
	last   time.Time
}

type rateLimiter struct {
	mu      sync.Mutex
	rate    float64
	burst   float64
	buckets map[string]*bucket
}

func newRateLimiter(rate float64, burst int) *rateLimiter {
	return &rateLimiter{rate: rate, burst: float64(burst), buckets: map[string]*bucket{}}
}

func (l *rateLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[key]
	if b == nil {
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
		if len(l.buckets) > 20000 {
			for k, v := range l.buckets {
				if now.Sub(v.last) > 10*time.Minute {
					delete(l.buckets, k)
				}
			}
		}
	}
	elapsed := now.Sub(b.last).Seconds()
	if elapsed > 0 {
		b.tokens += elapsed * l.rate
		if b.tokens > l.burst {
			b.tokens = l.burst
		}
		b.last = now
	}
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func rateKey(r *http.Request) string {
	// Use only the client IP so callers cannot split the limit by sending
	// arbitrary or invalid bearer tokens.
	return "ip:" + clientIP(r)
}

// --- Response writer wrapper (status capture + streaming support) ---

type statusWriter struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// --- Route registration ---

func (s *Server) add(method, pattern, summary, resource, verb string, h http.HandlerFunc) {
	s.routes = append(s.routes, routeInfo{Method: method, Pattern: pattern, Summary: summary, Resource: resource, Verb: verb, Auth: "user"})
	s.mux.HandleFunc(method+" "+pattern, s.wrapUser(resource, verb, h))
}

func (s *Server) addAgentRoute(method, pattern, summary string, h http.HandlerFunc) {
	s.routes = append(s.routes, routeInfo{Method: method, Pattern: pattern, Summary: summary, Auth: "agent"})
	s.mux.HandleFunc(method+" "+pattern, s.wrapAgent(h))
}

func (s *Server) addPublicRoute(method, pattern, summary string, h http.HandlerFunc) {
	s.routes = append(s.routes, routeInfo{Method: method, Pattern: pattern, Summary: summary, Auth: "public"})
	s.mux.HandleFunc(method+" "+pattern, s.wrapPublic(h))
}

func allowed(rules []auth.PolicyRule, resource, verb string) bool {
	return auth.Allowed(rules, resource, verb)
}

func shouldAudit(resource, verb string) bool {
	switch verb {
	case "create", "update", "patch", "delete":
		return true
	}
	switch resource {
	case "secrets", "access", "audit":
		return true
	}
	return false
}

func (s *Server) wrapUser(resource, verb string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		now := time.Now()
		if !s.limiter.allow(rateKey(r), now) {
			w.Header().Set("Retry-After", "1")
			writeError(w, http.StatusTooManyRequests, "RateLimited", "too many requests; slow down")
			return
		}
		p, err := s.authenticateUser(r)
		if err != nil {
			s.auditEvent(r, nil, resource, verb, http.StatusUnauthorized, "", "", err.Error())
			w.Header().Set("WWW-Authenticate", `Bearer realm="bowline"`)
			writeError(w, http.StatusUnauthorized, "Unauthorized", err.Error())
			return
		}
		if !allowed(p.Rules, resource, verb) {
			s.auditEvent(r, p, resource, verb, http.StatusForbidden, "", "", "permission denied")
			writeError(w, http.StatusForbidden, "Forbidden", fmt.Sprintf("user %q is not allowed to %s %s", p.Name, verb, resource))
			return
		}
		ai := &auditInfo{}
		ctx := context.WithValue(r.Context(), ctxPrincipal, p)
		ctx = context.WithValue(ctx, ctxAudit, ai)
		rec := &statusWriter{ResponseWriter: w}
		next(rec, r.WithContext(ctx))
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		if shouldAudit(resource, verb) || ai.message != "" {
			s.auditEvent(r, p, resource, verb, rec.status, ai.namespace, ai.name, ai.message)
		}
	}
}

func (s *Server) wrapAgent(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.limiter.allow(rateKey(r), time.Now()) {
			w.Header().Set("Retry-After", "1")
			writeError(w, http.StatusTooManyRequests, "RateLimited", "too many requests; slow down")
			return
		}
		p, err := s.authenticateAgent(r)
		if err != nil {
			w.Header().Set("WWW-Authenticate", `Bearer realm="bowline-agent"`)
			writeError(w, http.StatusUnauthorized, "Unauthorized", err.Error())
			return
		}
		if pathNode := r.PathValue("name"); pathNode != "" && pathNode != p.Node {
			writeError(w, http.StatusForbidden, "Forbidden", "an agent may only access its own node")
			return
		}
		ctx := context.WithValue(r.Context(), ctxPrincipal, p)
		next(w, r.WithContext(ctx))
	}
}

func (s *Server) wrapPublic(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.limiter.allow(rateKey(r), time.Now()) {
			w.Header().Set("Retry-After", "1")
			writeError(w, http.StatusTooManyRequests, "RateLimited", "too many requests; slow down")
			return
		}
		next(w, r)
	}
}

// --- Authentication ---

func (s *Server) authenticateUser(r *http.Request) (*principal, error) {
	if r.Header.Get("X-Bowline-Node") != "" {
		return nil, errors.New("agent credentials cannot be used on user endpoints")
	}
	tok := bearerToken(r)
	if tok == "" {
		return nil, errors.New("missing bearer token")
	}
	claims, err := s.tokens.Parse(tok)
	if err != nil {
		return nil, errors.New("invalid or expired token")
	}
	if claims.Type != "user" {
		return nil, errors.New("unsupported token type")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	user, err := storage.Users.Get(ctx, s.store, "", claims.Subject)
	if err != nil {
		return nil, errors.New("user no longer exists")
	}
	if user.Spec.Disabled {
		return nil, errors.New("user is disabled")
	}
	p := &principal{Type: "user", Name: user.Metadata.Name}
	bindings, err := storage.RoleBindings.List(ctx, s.store, "")
	if err != nil {
		return nil, errors.New("cannot load role bindings")
	}
	roles, err := storage.Roles.List(ctx, s.store, "")
	if err != nil {
		return nil, errors.New("cannot load roles")
	}
	roleByName := map[string]*v1.Role{}
	for _, role := range roles {
		roleByName[role.Metadata.Name] = role
	}
	seen := map[string]bool{}
	for _, b := range bindings {
		bound := false
		for _, sub := range b.Spec.Subjects {
			if sub.Kind == "User" && sub.Name == p.Name {
				bound = true
				break
			}
		}
		if !bound {
			continue
		}
		role := roleByName[b.Spec.RoleRef.Name]
		if role == nil {
			continue
		}
		if !seen[role.Metadata.Name] {
			seen[role.Metadata.Name] = true
			p.Roles = append(p.Roles, role.Metadata.Name)
		}
		for _, rule := range role.Spec.Rules {
			p.Rules = append(p.Rules, auth.PolicyRule{Resources: rule.Resources, Verbs: rule.Verbs})
		}
	}
	return p, nil
}

func (s *Server) authenticateAgent(r *http.Request) (*principal, error) {
	node := r.Header.Get("X-Bowline-Node")
	tok := bearerToken(r)
	if node == "" || tok == "" {
		return nil, errors.New("agent requests require X-Bowline-Node and a bearer credential")
	}
	if s.cfg.ClientCAFile != "" {
		if r.TLS == nil || len(r.TLS.VerifiedChains) == 0 {
			return nil, errors.New("this server requires a verified client certificate for agents (mTLS)")
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	ok, err := s.store.VerifyNodeCredential(ctx, node, auth.HashToken(tok))
	if err != nil {
		return nil, errors.New("cannot verify node credential")
	}
	if !ok {
		return nil, errors.New("invalid node credential")
	}
	return &principal{Type: "agent", Name: node, Node: node}, nil
}

// --- Audit ---

func (s *Server) auditEvent(r *http.Request, p *principal, resource, verb string, status int, ns, name, message string) {
	actor, actorType := "anonymous", "anonymous"
	if p != nil {
		actor = p.Name
		actorType = p.Type
	}
	result := "success"
	switch {
	case status == http.StatusUnauthorized:
		result = "unauthenticated"
	case status == http.StatusForbidden:
		result = "denied"
	case status >= 400:
		result = "failure"
	}
	reqID, _ := r.Context().Value(ctxRequestID).(string)
	traceID, _ := r.Context().Value(ctxTraceID).(string)
	rec := &v1.AuditRecord{
		Time: time.Now().UTC(), Actor: actor, ActorType: actorType, Verb: verb, Resource: resource,
		Namespace: ns, Name: name, Result: result, StatusCode: status, IP: clientIP(r),
		RequestID: reqID, TraceID: traceID, Message: message,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := s.store.AppendAudit(ctx, rec); err != nil {
		s.log.Error("failed to write audit record", "error", err)
	}
}

// --- Request tracing ---

func newRequestID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 16)
	}
	return fmt.Sprintf("%x", b)
}

func traceIDFromRequest(r *http.Request) string {
	tp := r.Header.Get("Traceparent")
	if tp == "" {
		return ""
	}
	parts := strings.Split(tp, "-")
	if len(parts) >= 4 && len(parts[1]) == 32 {
		return parts[1]
	}
	return ""
}

func (s *Server) withTracing(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := newRequestID()
		traceID := traceIDFromRequest(r)
		if traceID == "" {
			b := make([]byte, 16)
			_, _ = rand.Read(b)
			traceID = fmt.Sprintf("%x", b)
		}
		ctx := context.WithValue(r.Context(), ctxRequestID, reqID)
		ctx = context.WithValue(ctx, ctxTraceID, traceID)
		w.Header().Set("X-Request-ID", reqID)
		w.Header().Set("X-Trace-ID", traceID)
		rec := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(rec, r.WithContext(ctx))
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		d := time.Since(start)
		route := routeLabel(r)
		s.metrics.ObserveHTTP(r.Method, route, rec.status, d)
		args := []any{"method", r.Method, "path", r.URL.Path, "status", rec.status, "durationMs", float64(d.Microseconds()) / 1000, "requestId", reqID, "traceId", traceID, "ip", clientIP(r)}
		switch {
		case rec.status >= 500:
			s.log.Error("http request failed", args...)
		case rec.status >= 400:
			s.log.Warn("http request error", args...)
		case r.Method != http.MethodGet && r.Method != http.MethodHead:
			s.log.Info("http request", args...)
		default:
			s.log.Debug("http request", args...)
		}
	})
}

// routeLabel returns a low-cardinality route label: the matched pattern when
// available, otherwise the raw path (which is then only used for 404s).
func routeLabel(r *http.Request) string {
	// net/http stores the matched pattern in Request.Pattern (Go 1.23+).
	if r.Pattern != "" {
		return r.Pattern
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		return "unmatched"
	}
	return r.URL.Path
}

// rootHandler builds the top-level HTTP handler.
func (s *Server) rootHandler() http.Handler {
	return s.withTracing(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Serve static dashboard for non-API routes.
		if !strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api" && r.URL.Path != "/metrics" {
			s.serveStatic(w, r)
			return
		}
		s.mux.ServeHTTP(w, r)
	}))
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "MethodNotAllowed", "only GET and HEAD are supported for static files")
		return
	}
	if s.cfg.WebDir == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"name": "bowline", "message": "Bowline API server", "api": "/api/v1",
			"dashboard": "not configured; pass --web-dir pointing at web/dist to serve the dashboard",
		})
		return
	}
	clean := filepath.Clean("/" + r.URL.Path)
	full := filepath.Join(s.cfg.WebDir, clean)
	if !strings.HasPrefix(full, filepath.Clean(s.cfg.WebDir)) {
		writeError(w, http.StatusBadRequest, "BadRequest", "invalid path")
		return
	}
	fi, err := os.Stat(full)
	if err == nil && !fi.IsDir() {
		s.setStaticHeaders(w, full)
		http.ServeFile(w, r, full)
		return
	}
	if err == nil && fi.IsDir() {
		index := filepath.Join(full, "index.html")
		if fi2, err2 := os.Stat(index); err2 == nil && !fi2.IsDir() {
			s.setStaticHeaders(w, index)
			http.ServeFile(w, r, index)
			return
		}
	}
	// SPA fallback: unknown paths without a file extension serve index.html.
	if !strings.Contains(filepath.Base(clean), ".") {
		index := filepath.Join(s.cfg.WebDir, "index.html")
		if fi, err := os.Stat(index); err == nil && !fi.IsDir() {
			s.setStaticHeaders(w, index)
			http.ServeFile(w, r, index)
			return
		}
	}
	writeError(w, http.StatusNotFound, "NotFound", "file not found")
}

func (s *Server) setStaticHeaders(w http.ResponseWriter, path string) {
	if strings.HasSuffix(path, "index.html") {
		w.Header().Set("Cache-Control", "no-cache")
	} else if strings.Contains(path, string(filepath.Separator)+"assets"+string(filepath.Separator)) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
}
