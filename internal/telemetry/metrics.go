// Package telemetry provides Prometheus metrics for all Bowline components.
package telemetry

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics holds every Prometheus collector used by Bowline.
type Metrics struct {
	Registry *prometheus.Registry

	HTTPRequests *prometheus.CounterVec
	HTTPDuration *prometheus.HistogramVec
	HTTPInFlight prometheus.Gauge

	Reconciles        *prometheus.CounterVec
	ReconcileDur      *prometheus.HistogramVec
	QueueDepth        *prometheus.GaugeVec
	ControllerLastRun *prometheus.GaugeVec

	SchedulerAttempts  *prometheus.CounterVec
	SchedulerDuration  prometheus.Histogram
	PendingAllocations prometheus.Gauge

	AutomationActions *prometheus.CounterVec

	NodesByPhase              *prometheus.GaugeVec
	WorkloadsByPhase          *prometheus.GaugeVec
	AllocationsByPhase        *prometheus.GaugeVec
	RecommendationsBySeverity *prometheus.GaugeVec
	NodeHeartbeatAge          *prometheus.GaugeVec
	StorageObjects            *prometheus.GaugeVec
	IntelligenceLastRefresh   prometheus.Gauge
	AutomationLastEvaluation  prometheus.Gauge
	ApprovalsPending          prometheus.Gauge

	BuildInfo *prometheus.GaugeVec
}

// New creates a Metrics instance with a private registry.
func New(version string) *Metrics {
	reg := prometheus.NewRegistry()
	m := &Metrics{
		Registry: reg,
		HTTPRequests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bowline_http_requests_total",
			Help: "Total HTTP requests handled by the API server.",
		}, []string{"method", "route", "status"}),
		HTTPDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "bowline_http_request_duration_seconds",
			Help:    "HTTP request latency.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route"}),
		HTTPInFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "bowline_http_requests_in_flight",
			Help: "HTTP requests currently being served.",
		}),
		Reconciles: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bowline_controller_reconciles_total",
			Help: "Controller reconcile runs.",
		}, []string{"controller", "result"}),
		ReconcileDur: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "bowline_controller_reconcile_duration_seconds",
			Help:    "Controller reconcile latency.",
			Buckets: []float64{0.0005, 0.001, 0.005, 0.01, 0.05, 0.1, 0.5, 1},
		}, []string{"controller"}),
		QueueDepth: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bowline_controller_queue_depth",
			Help: "Items waiting in a controller work queue.",
		}, []string{"controller"}),
		ControllerLastRun: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bowline_controller_last_reconcile_timestamp_seconds",
			Help: "Unix timestamp of the last successful reconcile per controller.",
		}, []string{"controller"}),
		SchedulerAttempts: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bowline_scheduler_decisions_total",
			Help: "Scheduling decisions by outcome.",
		}, []string{"result", "strategy"}),
		SchedulerDuration: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "bowline_scheduler_decision_duration_seconds",
			Help:    "Time taken by one scheduling decision.",
			Buckets: []float64{0.00001, 0.00005, 0.0001, 0.0005, 0.001, 0.005, 0.01, 0.05},
		}),
		PendingAllocations: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "bowline_allocations_pending",
			Help: "Allocations waiting to be scheduled.",
		}),
		AutomationActions: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "bowline_automation_actions_total",
			Help: "Autonomous operations actions by action and state.",
		}, []string{"action", "state"}),
		NodesByPhase: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bowline_nodes", Help: "Nodes by phase.",
		}, []string{"phase"}),
		WorkloadsByPhase: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bowline_workloads", Help: "Workloads by phase.",
		}, []string{"phase"}),
		AllocationsByPhase: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bowline_allocations", Help: "Allocations by phase.",
		}, []string{"phase"}),
		RecommendationsBySeverity: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bowline_intelligence_recommendations", Help: "Open recommendations by severity.",
		}, []string{"severity"}),
		NodeHeartbeatAge: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bowline_node_heartbeat_age_seconds", Help: "Seconds since the last heartbeat from each node agent.",
		}, []string{"node"}),
		StorageObjects: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bowline_storage_objects", Help: "Stored resources by kind.",
		}, []string{"kind"}),
		IntelligenceLastRefresh: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "bowline_intelligence_last_refresh_timestamp_seconds", Help: "Unix time of the last intelligence refresh.",
		}),
		AutomationLastEvaluation: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "bowline_automation_last_evaluation_timestamp_seconds", Help: "Unix time of the last automation evaluation.",
		}),
		ApprovalsPending: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "bowline_approvals_pending", Help: "Approvals waiting for a decision.",
		}),
		BuildInfo: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "bowline_build_info",
			Help: "Bowline build information.",
		}, []string{"version"}),
	}
	reg.MustRegister(
		m.HTTPRequests, m.HTTPDuration, m.HTTPInFlight,
		m.Reconciles, m.ReconcileDur, m.QueueDepth, m.ControllerLastRun,
		m.SchedulerAttempts, m.SchedulerDuration, m.PendingAllocations,
		m.AutomationActions,
		m.NodesByPhase, m.WorkloadsByPhase, m.AllocationsByPhase,
		m.RecommendationsBySeverity, m.NodeHeartbeatAge, m.StorageObjects,
		m.IntelligenceLastRefresh, m.AutomationLastEvaluation, m.ApprovalsPending,
		m.BuildInfo,
	)
	m.BuildInfo.WithLabelValues(version).Set(1)
	return m
}

// Handler returns the Prometheus exposition handler.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.Registry, promhttp.HandlerOpts{})
}

// ObserveHTTP records one HTTP request.
func (m *Metrics) ObserveHTTP(method, route string, status int, d time.Duration) {
	if m == nil {
		return
	}
	m.HTTPRequests.WithLabelValues(method, route, strconv.Itoa(status)).Inc()
	m.HTTPDuration.WithLabelValues(method, route).Observe(d.Seconds())
}

// ObserveReconcile records one controller reconcile.
func (m *Metrics) ObserveReconcile(controller string, err error, d time.Duration) {
	if m == nil {
		return
	}
	res := "success"
	if err != nil {
		res = "error"
	}
	m.Reconciles.WithLabelValues(controller, res).Inc()
	m.ReconcileDur.WithLabelValues(controller).Observe(d.Seconds())
	if err == nil {
		m.ControllerLastRun.WithLabelValues(controller).Set(float64(time.Now().UnixNano()) / 1e9)
	}
}
