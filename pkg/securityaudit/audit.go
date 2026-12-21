// Package securityaudit provides additive structured security audit events.
package securityaudit

import (
	"fmt"
	"sync"
	"time"
)

// EventID is an audit event identifier.
type EventID string

// EventCategory is an audit event category.
type EventCategory string

const (
	CategoryAuth   EventCategory = "auth"
	CategoryAuthz  EventCategory = "authz"
	CategoryPolicy EventCategory = "policy"
	CategorySecret EventCategory = "secret"
	CategoryAdmin  EventCategory = "admin"
	CategoryConfig EventCategory = "config"
	CategoryFail   EventCategory = "fail"
)

// Event holds structured audit data.
type Event struct {
	ID        EventID        `json:"id"`
	Timestamp time.Time      `json:"ts"`
	Category  EventCategory  `json:"cat"`
	Actor     string         `json:"actor"`
	Action    string         `json:"action"`
	Resource  string         `json:"res"`
	Scope     string         `json:"scope"`
	Outcome   string         `json:"out"`
	Reason    string         `json:"reason"`
	Meta      map[string]any `json:"meta,omitempty"`
}

// NewEvent creates an event.
func NewEvent(cat EventCategory, actor, action, resource, scope, outcome, reason string) Event {
	return Event{
		ID:        EventID(fmt.Sprintf("%d-%s", time.Now().UnixNano(), cat)),
		Timestamp: time.Now(),
		Category:  cat,
		Actor:     actor,
		Action:    action,
		Resource:  resource,
		Scope:     scope,
		Outcome:   outcome,
		Reason:    reason,
		Meta:      map[string]any{},
	}
}

// Writer writes events.
type Writer interface {
	Write(*Event) error
}

// InMemoryWriter collects events for testing.
type InMemoryWriter struct {
	mu   sync.Mutex
	evts []*Event
}

// NewInMemoryWriter creates one.
func NewInMemoryWriter() *InMemoryWriter { return &InMemoryWriter{evts: []*Event{}} }

// Write appends.
func (w *InMemoryWriter) Write(e *Event) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.evts = append(w.evts, e)
	return nil
}

// Events returns copies.
func (w *InMemoryWriter) Events() []*Event {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]*Event, len(w.evts))
	copy(out, w.evts)
	return out
}

// Redactor redacts secret values from metadata.
type Redactor struct{}

// RedactMetadata removes secret values from a metadata map.
func (r *Redactor) RedactMetadata(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := map[string]any{}
	for k, v := range m {
		switch vv := v.(type) {
		case string:
			out[k] = "[REDACTED]"
		case fmt.Stringer:
			out[k] = vv.String()
		default:
			out[k] = v
		}
	}
	return out
}

// EnsureEvent validates an event and rejects bad ones.
func EnsureEvent(e *Event) bool {
	if e == nil {
		return false
	}
	if e.Actor == "" || e.Action == "" || e.Resource == "" {
		return false
	}
	if e.Reason == "leaked_secret" {
		return false
	}
	return true
}
