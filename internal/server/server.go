// Package server implements the Bowline API server and control plane.
//
// The API server owns all persistent state. Controllers, the scheduler, the
// intelligence engine and the automation engine run inside the same process
// by default and share the store; they are separate packages with their own
// tests and can be disabled with flags.
package server

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/auth"
	"github.com/Mujtaba2598/Bowline/internal/automation"
	"github.com/Mujtaba2598/Bowline/internal/controllers"
	"github.com/Mujtaba2598/Bowline/internal/eventbus"
	"github.com/Mujtaba2598/Bowline/internal/intel"
	"github.com/Mujtaba2598/Bowline/internal/storage"
	"github.com/Mujtaba2598/Bowline/internal/telemetry"
	"github.com/Mujtaba2598/Bowline/pkg/version"
)

// Config holds API server settings. Zero values are replaced by defaults in
// New.
type Config struct {
	DataDir            string
	ListenAddr         string
	TLSCertFile        string
	TLSKeyFile         string
	ClientCAFile       string
	AdminPassword      string
	JoinToken          string
	JWTSecret          string
	TokenTTL           time.Duration
	RateLimitPerSecond float64
	RateLimitBurst     int
	NodeTimeout        time.Duration
	EventRetention     time.Duration
	SampleRetention    time.Duration
	MaxLogLines        int
	ChangeLogLimit     int64
	EnableControllers  bool
	EnableIntelligence bool
	EnableAutomation   bool
	WebDir             string

	// StorePath overrides the SQLite file path (used by tests). Default is
	// DataDir/bowline.db.
	StorePath string
}

// Server is the Bowline control plane.
type Server struct {
	cfg     Config
	store   *storage.Store
	bus     *eventbus.Bus
	metrics *telemetry.Metrics
	log     *slog.Logger
	tokens  *auth.TokenManager
	secrets *auth.SecretBox

	joinMu    sync.RWMutex
	joinToken string

	intel      *intel.Engine
	automation *automation.Engine
	ctlRuntime *controllers.Runtime
	ctlManager *controllers.Manager

	started time.Time

	mux        *http.ServeMux
	routes     []routeInfo
	limiter    *rateLimiter
	httpServer *http.Server
	serveErr   chan error
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	bgCtx      context.Context
	closed     bool
	closeMu    sync.Mutex
}

// New creates a server, opens storage, bootstraps default objects and
// registers routes. Call Start to begin serving.
func New(cfg Config, logger *slog.Logger) (*Server, error) {
	if logger == nil {
		logger = slog.Default()
	}
	if cfg.DataDir == "" {
		cfg.DataDir = "./.bowline"
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":8080"
	}
	if cfg.TokenTTL <= 0 {
		cfg.TokenTTL = 12 * time.Hour
	}
	if cfg.RateLimitPerSecond <= 0 {
		cfg.RateLimitPerSecond = 200
	}
	if cfg.RateLimitBurst <= 0 {
		cfg.RateLimitBurst = 400
	}
	if cfg.NodeTimeout <= 0 {
		cfg.NodeTimeout = 15 * time.Second
	}
	if cfg.EventRetention <= 0 {
		cfg.EventRetention = 24 * time.Hour
	}
	if cfg.SampleRetention <= 0 {
		cfg.SampleRetention = 6 * time.Hour
	}
	if cfg.MaxLogLines <= 0 {
		cfg.MaxLogLines = 2000
	}
	if cfg.ChangeLogLimit <= 0 {
		cfg.ChangeLogLimit = 5000
	}
	if err := os.MkdirAll(cfg.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("server: create data dir: %w", err)
	}
	storePath := cfg.StorePath
	if storePath == "" {
		storePath = filepath.Join(cfg.DataDir, "bowline.db")
	}
	store, err := storage.Open(storePath)
	if err != nil {
		return nil, err
	}
	s := &Server{
		cfg:     cfg,
		store:   store,
		log:     logger,
		metrics: telemetry.New(version.Version),
		started: time.Now(),
		mux:     http.NewServeMux(),
		limiter: newRateLimiter(cfg.RateLimitPerSecond, cfg.RateLimitBurst),
	}
	s.bus = eventbus.New(store, logger)
	if err := s.initSecrets(); err != nil {
		_ = store.Close()
		return nil, err
	}
	ctx := context.Background()
	if err := s.bootstrap(ctx); err != nil {
		_ = store.Close()
		return nil, err
	}

	s.intel = intel.New(store, s.bus, logger)
	s.automation = automation.New(store, s.bus, s.metrics, logger)
	s.ctlRuntime = &controllers.Runtime{
		Store: store, Bus: s.bus, Metrics: s.metrics, Log: logger,
		NodeTimeout: cfg.NodeTimeout, EventRetention: cfg.EventRetention,
		SampleRetention: cfg.SampleRetention, ChangeLogLimit: cfg.ChangeLogLimit,
		MaxLogLines:    cfg.MaxLogLines,
		DemandProvider: s.intel.DemandForecast,
	}
	s.ctlManager = controllers.NewManager(s.ctlRuntime,
		&controllers.WorkloadReconciler{},
		&controllers.AllocationReconciler{},
		&controllers.NodeReconciler{},
		&controllers.SchedulerReconciler{},
		&controllers.GarbageCollectionReconciler{},
		&controllers.ClusterReconciler{},
	)
	s.registerRoutes()
	return s, nil
}

// Store exposes the store for tests. Production code inside other packages
// receives it through constructors.
func (s *Server) Store() *storage.Store { return s.store }

// Metrics exposes the Prometheus metrics registry.
func (s *Server) Metrics() *telemetry.Metrics { return s.metrics }

// Intel exposes the intelligence engine (used by tests).
func (s *Server) Intel() *intel.Engine { return s.intel }

// Automation exposes the automation engine (used by tests).
func (s *Server) Automation() *automation.Engine { return s.automation }

// Controllers exposes the controller manager (used by tests).
func (s *Server) Controllers() *controllers.Manager { return s.ctlManager }

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// initSecrets loads or creates the JWT signing secret, the secret-encryption
// key and the agent join token.
func (s *Server) initSecrets() error {
	ctx := context.Background()
	jwtSecret := s.cfg.JWTSecret
	if jwtSecret == "" {
		jwtSecret = os.Getenv("BOWLINE_JWT_SECRET")
	}
	if jwtSecret == "" {
		v, ok, err := s.store.GetMeta(ctx, "jwt_secret")
		if err != nil {
			return err
		}
		if ok && v != "" {
			jwtSecret = v
		} else {
			gen, err := randomHex(32)
			if err != nil {
				return err
			}
			if err := s.store.SetMeta(ctx, "jwt_secret", gen); err != nil {
				return err
			}
			jwtSecret = gen
		}
	}
	s.tokens = auth.NewTokenManager([]byte(jwtSecret), s.cfg.TokenTTL)

	// Encryption key for secrets: env (base64 or hex) or key file in data dir.
	var key []byte
	if envKey := os.Getenv("BOWLINE_ENCRYPTION_KEY"); envKey != "" {
		if b, err := base64.StdEncoding.DecodeString(envKey); err == nil && len(b) == 32 {
			key = b
		} else if b, err := hex.DecodeString(envKey); err == nil && len(b) == 32 {
			key = b
		} else if len(envKey) == 32 {
			key = []byte(envKey)
		} else {
			return errors.New("BOWLINE_ENCRYPTION_KEY must be 32 bytes (base64, hex or raw)")
		}
	} else {
		keyPath := filepath.Join(s.cfg.DataDir, "encryption.key")
		if b, err := os.ReadFile(keyPath); err == nil && len(b) == 32 {
			key = b
		} else {
			gen, err := auth.GenerateEncryptionKey()
			if err != nil {
				return err
			}
			if err := os.WriteFile(keyPath, gen, 0o600); err != nil {
				return fmt.Errorf("server: write encryption key: %w", err)
			}
			key = gen
		}
	}
	box, err := auth.NewSecretBox(key)
	if err != nil {
		return err
	}
	s.secrets = box

	// Agent join token: env or data dir file.
	token := s.cfg.JoinToken
	if token == "" {
		token = os.Getenv("BOWLINE_JOIN_TOKEN")
	}
	if token == "" {
		tokenPath := filepath.Join(s.cfg.DataDir, "join-token")
		if b, err := os.ReadFile(tokenPath); err == nil && len(strings.TrimSpace(string(b))) >= 16 {
			token = strings.TrimSpace(string(b))
		} else {
			gen, err := randomHex(32)
			if err != nil {
				return err
			}
			if err := os.WriteFile(tokenPath, []byte(gen+"\n"), 0o600); err != nil {
				return fmt.Errorf("server: write join token: %w", err)
			}
			token = gen
		}
	}
	s.joinToken = token
	return nil
}

// DefaultRoles returns the built-in RBAC roles.
func DefaultRoles() []*v1.Role {
	mk := func(name, desc string, rules ...v1.PolicyRule) *v1.Role {
		return &v1.Role{
			TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindRole},
			Metadata: v1.ObjectMeta{Name: name, Labels: map[string]string{"bowline.io/builtin": "true"}},
			Spec:     v1.RoleSpec{Description: desc, Rules: rules},
		}
	}
	return []*v1.Role{
		mk("cluster-admin", "Full access to every resource and action", v1.PolicyRule{Resources: []string{"*"}, Verbs: []string{"*"}}),
		mk("operator", "Manage workloads, approvals, policies and nodes; read everything except access, audit and secrets",
			v1.PolicyRule{Resources: []string{"workloads"}, Verbs: []string{"get", "list", "watch", "create", "update", "patch", "delete"}},
			v1.PolicyRule{Resources: []string{"nodes"}, Verbs: []string{"get", "list", "watch", "update"}},
			v1.PolicyRule{Resources: []string{"allocations", "events", "logs", "clusters", "metrics", "runtime", "system", "config", "scheduler", "intelligence"}, Verbs: []string{"get", "list", "watch"}},
			v1.PolicyRule{Resources: []string{"scheduler", "intelligence"}, Verbs: []string{"create"}},
			v1.PolicyRule{Resources: []string{"recommendations"}, Verbs: []string{"get", "list", "watch", "update"}},
			v1.PolicyRule{Resources: []string{"automation", "approvals"}, Verbs: []string{"get", "list", "watch", "update"}},
		),
		mk("viewer", "Read-only access to cluster state, logs, metrics and intelligence",
			v1.PolicyRule{Resources: []string{"workloads", "nodes", "allocations", "events", "logs", "clusters", "metrics", "runtime", "system", "config", "scheduler", "intelligence", "recommendations", "automation", "approvals"}, Verbs: []string{"get", "list", "watch"}},
		),
	}
}

// DefaultPolicy returns the built-in automation policy. Only rescheduling an
// allocation that failed under restartPolicy Never is automatic; cordoning,
// draining, restarting and scaling require operator approval.
func DefaultPolicy() *v1.AutomationPolicy {
	return &v1.AutomationPolicy{
		TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindAutomationPolicy},
		Metadata: v1.ObjectMeta{Name: "default", Namespace: v1.DefaultNamespace, Labels: map[string]string{"bowline.io/builtin": "true"}},
		Spec: v1.AutomationPolicySpec{
			Enabled:            true,
			Mode:               v1.PolicyModeEnforce,
			AllowedActions:     []string{v1.ActionRescheduleAllocation, v1.ActionCordonNode, v1.ActionDrainNode, v1.ActionRestartWorkload, v1.ActionScaleWorkload},
			RequireApprovalFor: []string{v1.ActionDrainNode, v1.ActionCordonNode, v1.ActionRestartWorkload, v1.ActionScaleWorkload},
			MaxActionsPerHour:  20,
			FailureThreshold:   3,
			ApprovalTTLMinutes: 60,
			Description:        "Default policy: automatic reschedule of failed Never-restart allocations; approval required for cordon, drain, restart and scale.",
		},
	}
}

func (s *Server) bootstrap(ctx context.Context) error {
	for _, r := range DefaultRoles() {
		if err := storage.Roles.Create(ctx, s.store, r); err != nil && !errors.Is(err, storage.ErrAlreadyExists) {
			return err
		}
	}
	if _, err := storage.Clusters.Get(ctx, s.store, "", v1.DefaultCluster); errors.Is(err, storage.ErrNotFound) {
		cl := &v1.Cluster{
			TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindCluster},
			Metadata: v1.ObjectMeta{Name: v1.DefaultCluster},
			Spec:     v1.ClusterSpec{Description: "Default local cluster"},
		}
		if err := storage.Clusters.Create(ctx, s.store, cl); err != nil && !errors.Is(err, storage.ErrAlreadyExists) {
			return err
		}
	} else if err != nil {
		return err
	}
	if _, err := storage.AutomationPolicies.Get(ctx, s.store, v1.DefaultNamespace, "default"); errors.Is(err, storage.ErrNotFound) {
		if err := storage.AutomationPolicies.Create(ctx, s.store, DefaultPolicy()); err != nil && !errors.Is(err, storage.ErrAlreadyExists) {
			return err
		}
	} else if err != nil {
		return err
	}
	binding := &v1.RoleBinding{
		TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindRoleBinding},
		Metadata: v1.ObjectMeta{Name: "admin"},
		Spec:     v1.RoleBindingSpec{Subjects: []v1.Subject{{Kind: "User", Name: "admin"}}, RoleRef: v1.RoleRef{Kind: "Role", Name: "cluster-admin"}},
	}
	if _, err := storage.RoleBindings.Get(ctx, s.store, "", "admin"); errors.Is(err, storage.ErrNotFound) {
		if err := storage.RoleBindings.Create(ctx, s.store, binding); err != nil && !errors.Is(err, storage.ErrAlreadyExists) {
			return err
		}
	} else if err != nil {
		return err
	}

	// Bootstrap the admin user when no users exist.
	users, err := storage.Users.List(ctx, s.store, "")
	if err != nil {
		return err
	}
	if len(users) == 0 {
		password := s.cfg.AdminPassword
		if password == "" {
			password = os.Getenv("BOWLINE_ADMIN_PASSWORD")
		}
		generated := false
		if password == "" {
			gen, err := randomHex(12)
			if err != nil {
				return err
			}
			password = gen
			generated = true
		}
		hash, err := auth.HashPassword(password)
		if err != nil {
			return fmt.Errorf("server: bootstrap admin password: %w", err)
		}
		admin := &v1.User{
			TypeMeta: v1.TypeMeta{APIVersion: v1.APIVersion, Kind: v1.KindUser},
			Metadata: v1.ObjectMeta{Name: "admin"},
			Spec:     v1.UserSpec{DisplayName: "Cluster Administrator", PasswordHash: hash},
		}
		if err := storage.Users.Create(ctx, s.store, admin); err != nil && !errors.Is(err, storage.ErrAlreadyExists) {
			return err
		}
		if generated {
			pwPath := filepath.Join(s.cfg.DataDir, "admin-password")
			if err := os.WriteFile(pwPath, []byte(password+"\n"), 0o600); err != nil {
				return fmt.Errorf("server: write admin password: %w", err)
			}
			s.log.Info("bootstrap admin user created; generated password written to file", "user", "admin", "passwordFile", pwPath)
		} else {
			s.log.Info("bootstrap admin user created", "user", "admin")
		}
	}
	return nil
}

// Start binds the listener and starts background components.
func (s *Server) Start(ctx context.Context) error {
	s.closeMu.Lock()
	if s.closed {
		s.closeMu.Unlock()
		return errors.New("server: already closed")
	}
	s.closeMu.Unlock()

	ln, err := net.Listen("tcp", s.cfg.ListenAddr)
	if err != nil {
		return fmt.Errorf("server: listen on %s: %w", s.cfg.ListenAddr, err)
	}
	if s.cfg.TLSCertFile != "" || s.cfg.TLSKeyFile != "" {
		if s.cfg.TLSCertFile == "" || s.cfg.TLSKeyFile == "" {
			_ = ln.Close()
			return errors.New("server: both TLS certificate and key files are required for TLS")
		}
		cert, err := tls.LoadX509KeyPair(s.cfg.TLSCertFile, s.cfg.TLSKeyFile)
		if err != nil {
			_ = ln.Close()
			return fmt.Errorf("server: load TLS certificate: %w", err)
		}
		tlsCfg := &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}
		if s.cfg.ClientCAFile != "" {
			pem, err := os.ReadFile(s.cfg.ClientCAFile)
			if err != nil {
				_ = ln.Close()
				return fmt.Errorf("server: read client CA: %w", err)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				_ = ln.Close()
				return errors.New("server: client CA file contains no valid certificates")
			}
			tlsCfg.ClientCAs = pool
			tlsCfg.ClientAuth = tls.VerifyClientCertIfGiven
		}
		ln = tls.NewListener(ln, tlsCfg)
	}

	bgCtx, cancel := context.WithCancel(context.Background())
	s.bgCtx = bgCtx
	s.cancel = cancel

	s.httpServer = &http.Server{
		Handler:           s.rootHandler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	s.serveErr = make(chan error, 1)
	go func() {
		if err := s.httpServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			s.serveErr <- err
		}
		close(s.serveErr)
	}()

	if s.cfg.EnableControllers {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.ctlManager.Run(bgCtx)
		}()
	}
	if s.cfg.EnableIntelligence {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.intel.Run(bgCtx)
		}()
	}
	if s.cfg.EnableAutomation {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.automation.Run(bgCtx)
		}()
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.metricsLoop(bgCtx)
	}()
	s.log.Info("bowline API server started", "addr", s.cfg.ListenAddr, "tls", s.cfg.TLSCertFile != "", "mtls", s.cfg.ClientCAFile != "",
		"controllers", s.cfg.EnableControllers, "intelligence", s.cfg.EnableIntelligence, "automation", s.cfg.EnableAutomation)
	return nil
}

// ServeError returns a channel that receives a fatal HTTP serve error, or is
// closed on normal shutdown.
func (s *Server) ServeError() <-chan error { return s.serveErr }

// Shutdown stops the HTTP server and background components and closes storage.
func (s *Server) Shutdown(ctx context.Context) error {
	s.closeMu.Lock()
	if s.closed {
		s.closeMu.Unlock()
		return nil
	}
	s.closed = true
	s.closeMu.Unlock()

	if s.cancel != nil {
		s.cancel()
	}
	var errs []string
	if s.httpServer != nil {
		if err := s.httpServer.Shutdown(ctx); err != nil {
			errs = append(errs, "http shutdown: "+err.Error())
			_ = s.httpServer.Close()
		}
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		errs = append(errs, "background components did not stop before the deadline")
	}
	if err := s.store.Close(); err != nil {
		errs = append(errs, "store close: "+err.Error())
	}
	if len(errs) > 0 {
		return errors.New(strings.Join(errs, "; "))
	}
	return nil
}

// metricsLoop periodically updates gauges that describe cluster state.
func (s *Server) metricsLoop(ctx context.Context) {
	s.updateGauges(ctx)
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.updateGauges(ctx)
		}
	}
}

func (s *Server) updateGauges(ctx context.Context) {
	nodes, err := storage.Nodes.List(ctx, s.store, "")
	if err == nil {
		phaseCount := map[string]int{}
		for _, n := range nodes {
			phaseCount[n.Status.Phase]++
			last := n.Status.HeartbeatAt
			if last.IsZero() {
				last = n.Status.RegisteredAt
			}
			age := time.Since(last).Seconds()
			if age < 0 {
				age = 0
			}
			s.metrics.NodeHeartbeatAge.WithLabelValues(n.Metadata.Name).Set(age)
		}
		s.metrics.NodesByPhase.Reset()
		for p, c := range phaseCount {
			s.metrics.NodesByPhase.WithLabelValues(p).Set(float64(c))
		}
	}
	if wls, err := storage.Workloads.List(ctx, s.store, ""); err == nil {
		phaseCount := map[string]int{}
		for _, w := range wls {
			phaseCount[w.Status.Phase]++
		}
		s.metrics.WorkloadsByPhase.Reset()
		for p, c := range phaseCount {
			s.metrics.WorkloadsByPhase.WithLabelValues(p).Set(float64(c))
		}
	}
	if allocs, err := storage.Allocations.List(ctx, s.store, ""); err == nil {
		phaseCount := map[string]int{}
		for _, a := range allocs {
			phaseCount[a.Status.Phase]++
		}
		s.metrics.AllocationsByPhase.Reset()
		for p, c := range phaseCount {
			s.metrics.AllocationsByPhase.WithLabelValues(p).Set(float64(c))
		}
	}
	if recs, err := storage.Recommendations.List(ctx, s.store, ""); err == nil {
		sev := map[string]int{}
		for _, r := range recs {
			if r.Status.State == "dismissed" {
				continue
			}
			sev[r.Spec.Severity]++
		}
		s.metrics.RecommendationsBySeverity.Reset()
		for sv, c := range sev {
			s.metrics.RecommendationsBySeverity.WithLabelValues(sv).Set(float64(c))
		}
	}
	if st, err := s.store.Stats(ctx); err == nil {
		s.metrics.StorageObjects.Reset()
		for kind, c := range st.ObjectsByKind {
			s.metrics.StorageObjects.WithLabelValues(kind).Set(float64(c))
		}
	}
	if a := s.intel.Assessment(ctx); !a.GeneratedAt.IsZero() {
		s.metrics.IntelligenceLastRefresh.Set(float64(a.GeneratedAt.Unix()))
	}
	if h := s.automation.Health(ctx); h.LastEvaluatedAt != nil {
		s.metrics.AutomationLastEvaluation.Set(float64(h.LastEvaluatedAt.Unix()))
		s.metrics.ApprovalsPending.Set(float64(h.PendingApprovals))
	}
}
