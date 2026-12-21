// Package controllers implements Bowline's reconciliation controllers.
//
// Every controller is a Reconciler: it observes state through the store,
// computes the difference from the desired state and acts idempotently. The
// Manager gives each reconciler a work queue, rate-limited retries, periodic
// resyncs and a change-stream pump, and reports controller health.
package controllers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/eventbus"
	"github.com/Mujtaba2598/Bowline/internal/storage"
	"github.com/Mujtaba2598/Bowline/internal/telemetry"
	"github.com/Mujtaba2598/Bowline/internal/workqueue"
)

// Runtime is the shared dependency set for controllers.
type Runtime struct {
	Store           *storage.Store
	Bus             *eventbus.Bus
	Metrics         *telemetry.Metrics
	Log             *slog.Logger
	NodeTimeout     time.Duration
	EventRetention  time.Duration
	SampleRetention time.Duration
	ChangeLogLimit  int64
	MaxLogLines     int
	// DemandProvider returns forecast resource demand per "namespace/workload"
	// for predictive scheduling. It may be nil.
	DemandProvider func(ctx context.Context) map[string]v1.ResourceList
	Now            func() time.Time
}

// NowTime returns the configured clock or the real time.
func (rt *Runtime) NowTime() time.Time {
	if rt.Now != nil {
		return rt.Now()
	}
	return time.Now()
}

// Emit publishes an event through the bus.
func (rt *Runtime) Emit(ctx context.Context, ev *v1.Event) {
	if rt.Bus != nil {
		rt.Bus.Emit(ctx, ev)
	}
}

// Reconciler is one controller.
type Reconciler interface {
	// Name is the unique controller name.
	Name() string
	// ResyncPeriod is how often every key is enqueued again.
	ResyncPeriod() time.Duration
	// WatchKinds lists resource kinds whose changes enqueue keys.
	WatchKinds() []string
	// Keys returns all keys to enqueue on start and on each resync.
	Keys(ctx context.Context, rt *Runtime) ([]string, error)
	// KeyFor maps a change to a queue key. It returns false to ignore it.
	KeyFor(change v1.Change) (string, bool)
	// Reconcile brings one key closer to the desired state. It must be
	// idempotent.
	Reconcile(ctx context.Context, rt *Runtime, key string) error
}

// RequeueAfter asks the manager to retry a key after a delay without counting
// the attempt as an error.
type RequeueAfter struct {
	After  time.Duration
	Reason string
}

func (e *RequeueAfter) Error() string {
	if e.Reason != "" {
		return "requeue after " + e.After.String() + ": " + e.Reason
	}
	return "requeue after " + e.After.String()
}

// ControllerStatus is the health snapshot of one controller.
type ControllerStatus struct {
	Name              string     `json:"name"`
	ResyncSeconds     float64    `json:"resyncSeconds"`
	Workers           int        `json:"workers"`
	QueueDepth        int        `json:"queueDepth"`
	Reconciles        int64      `json:"reconciles"`
	Errors            int64      `json:"errors"`
	ConsecutiveErrors int64      `json:"consecutiveErrors"`
	LastReconcileAt   *time.Time `json:"lastReconcileAt,omitempty"`
	LastSuccessAt     *time.Time `json:"lastSuccessAt,omitempty"`
	LastError         string     `json:"lastError,omitempty"`
	LastDurationMs    float64    `json:"lastDurationMs"`
	Healthy           bool       `json:"healthy"`
	Stalled           bool       `json:"stalled"`
}

type controllerStats struct {
	mu     sync.Mutex
	status ControllerStatus
}

func (s *controllerStats) record(key string, err error, d time.Duration, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := &s.status
	st.Reconciles++
	st.LastReconcileAt = &now
	st.LastDurationMs = float64(d.Microseconds()) / 1000.0
	if err != nil {
		st.Errors++
		st.ConsecutiveErrors++
		st.LastError = fmt.Sprintf("%s: %v", key, err)
	} else {
		st.ConsecutiveErrors = 0
		st.LastSuccessAt = &now
	}
}

func (s *controllerStats) recordResyncErr(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status.LastError = "resync: " + err.Error()
}

// Manager runs all controllers.
type Manager struct {
	rt      *Runtime
	order   []Reconciler
	queues  map[string]*workqueue.Queue
	stats   map[string]*controllerStats
	workers int
	logger  *slog.Logger
}

// NewManager builds a manager for the given reconcilers.
func NewManager(rt *Runtime, reconcilers ...Reconciler) *Manager {
	m := &Manager{
		rt:      rt,
		order:   reconcilers,
		queues:  map[string]*workqueue.Queue{},
		stats:   map[string]*controllerStats{},
		workers: 2,
		logger:  rt.Log,
	}
	if m.logger == nil {
		m.logger = slog.Default()
	}
	for _, r := range reconcilers {
		m.queues[r.Name()] = workqueue.New(50*time.Millisecond, 30*time.Second)
		m.stats[r.Name()] = &controllerStats{status: ControllerStatus{Name: r.Name(), ResyncSeconds: r.ResyncPeriod().Seconds(), Workers: m.workers}}
	}
	return m
}

// Run runs all controllers until ctx is cancelled, then waits for workers to
// stop. It is safe to call once.
func (m *Manager) Run(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup

	for _, r := range m.order {
		r := r
		q := m.queues[r.Name()]
		st := m.stats[r.Name()]
		for i := 0; i < m.workers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					key, shutdown := q.Get(ctx)
					if shutdown {
						return
					}
					m.runOnce(ctx, r, q, st, key)
				}
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.resyncLoop(ctx, r, q, st)
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		m.changePump(ctx)
	}()
	wg.Wait()
}

func (m *Manager) runOnce(ctx context.Context, r Reconciler, q *workqueue.Queue, st *controllerStats, key string) {
	start := time.Now()
	err := m.safeReconcile(ctx, r, key)
	d := time.Since(start)
	var ra *RequeueAfter
	if errors.As(err, &ra) {
		st.record(key, nil, d, time.Now())
		q.Forget(key)
		q.AddAfter(key, ra.After)
		if m.rt.Metrics != nil {
			m.rt.Metrics.ObserveReconcile(r.Name(), nil, d)
		}
		return
	}
	st.record(key, err, d, time.Now())
	if m.rt.Metrics != nil {
		m.rt.Metrics.ObserveReconcile(r.Name(), err, d)
	}
	if err != nil {
		if ctx.Err() == nil {
			m.logger.Warn("controller reconcile failed", "controller", r.Name(), "key", key, "error", err)
		}
		q.AddRateLimited(key)
		return
	}
	q.Forget(key)
}

func (m *Manager) safeReconcile(ctx context.Context, r Reconciler, key string) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic in %s reconcile(%s): %v", r.Name(), key, p)
			m.logger.Error("controller panic", "controller", r.Name(), "key", key, "panic", p, "stack", string(debug.Stack()))
		}
	}()
	return r.Reconcile(ctx, m.rt, key)
}

func (m *Manager) resyncLoop(ctx context.Context, r Reconciler, q *workqueue.Queue, st *controllerStats) {
	enqueue := func() {
		keys, err := r.Keys(ctx, m.rt)
		if err != nil {
			if ctx.Err() == nil {
				m.logger.Warn("controller resync list failed", "controller", r.Name(), "error", err)
			}
			st.recordResyncErr(err)
			return
		}
		for _, k := range keys {
			q.Add(k)
		}
	}
	enqueue()
	ticker := time.NewTicker(r.ResyncPeriod())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			enqueue()
		}
	}
}

func (m *Manager) changePump(ctx context.Context) {
	cursor, err := m.rt.Store.Revision(ctx)
	if err != nil {
		m.logger.Error("controller change pump: cannot read revision", "error", err)
		cursor = 0
	}
	poll := time.NewTicker(250 * time.Millisecond)
	defer poll.Stop()
	notify := m.rt.Store.Notify()
	for {
		changes, err := m.rt.Store.ChangesSince(ctx, cursor, 500)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			m.logger.Warn("controller change pump read failed", "error", err)
		} else if len(changes) > 0 {
			for _, c := range changes {
				if c.Revision > cursor {
					cursor = c.Revision
				}
				for _, r := range m.order {
					if !watches(r, c.Kind) {
						continue
					}
					if key, ok := r.KeyFor(c); ok {
						m.queues[r.Name()].Add(key)
					}
				}
			}
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-notify:
		case <-poll.C:
		}
	}
}

func watches(r Reconciler, kind string) bool {
	for _, k := range r.WatchKinds() {
		if k == "*" || k == kind {
			return true
		}
	}
	return false
}

// Status returns a health snapshot of every controller.
func (m *Manager) Status() []ControllerStatus {
	out := make([]ControllerStatus, 0, len(m.order))
	now := time.Now()
	for _, r := range m.order {
		st := m.stats[r.Name()]
		q := m.queues[r.Name()]
		st.mu.Lock()
		cp := st.status
		st.mu.Unlock()
		cp.QueueDepth = q.Len()
		cp.Workers = m.workers
		// A controller is stalled when it has not completed a reconcile
		// recently. Resync normally enqueues work, so a healthy controller
		// always makes progress.
		limit := 10 * r.ResyncPeriod()
		if limit < 5*time.Second {
			limit = 5 * time.Second
		}
		last := time.Time{}
		if cp.LastReconcileAt != nil {
			last = *cp.LastReconcileAt
		}
		cp.Stalled = cp.Reconciles > 0 && now.Sub(last) > limit
		cp.Healthy = cp.ConsecutiveErrors < 5 && !cp.Stalled
		out = append(out, cp)
	}
	return out
}
