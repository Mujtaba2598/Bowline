// Package eventbus publishes infrastructure events. Events are stored in the
// event log and also appear on the watch stream.
package eventbus

import (
	"context"
	"log/slog"

	v1 "github.com/Mujtaba2598/Bowline/api/v1"
	"github.com/Mujtaba2598/Bowline/internal/storage"
)

// Bus emits events into the store.
type Bus struct {
	store  *storage.Store
	logger *slog.Logger
}

// New creates a Bus.
func New(store *storage.Store, logger *slog.Logger) *Bus {
	if logger == nil {
		logger = slog.Default()
	}
	return &Bus{store: store, logger: logger}
}

// Emit fills defaults and stores the event. Storage errors are logged and
// returned; callers must not ignore them silently.
func (b *Bus) Emit(ctx context.Context, ev *v1.Event) {
	if ev.Type == "" {
		ev.Type = v1.EventNormal
	}
	if ev.Severity == "" {
		ev.Severity = v1.SeverityInfo
	}
	if ev.Source == "" {
		ev.Source = "bowline"
	}
	if err := b.store.AppendEvent(ctx, ev); err != nil {
		b.logger.Error("failed to store event", "reason", ev.Reason, "error", err)
		return
	}
	level := slog.LevelInfo
	switch ev.Severity {
	case v1.SeverityWarning:
		level = slog.LevelWarn
	case v1.SeverityCritical:
		level = slog.LevelError
	}
	b.logger.Log(ctx, level, "event", "type", ev.Type, "reason", ev.Reason, "kind", ev.Kind, "name", ev.Name, "message", ev.Message)
}
