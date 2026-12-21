// Package controllerownership provides leader-owned controller execution
// guards using fencing tokens.
package controllerownership

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Mujtaba2598/Bowline/pkg/ha"
)

// Guard wraps a ha.Manager and validates leadership before operations.
type Guard struct {
	manager *ha.Manager
	token   int64
}

// NewGuard creates a guard.
func NewGuard(db *sql.DB, name, owner string, ttlSeconds int) *Guard {
	ttl := 0
	if ttlSeconds > 0 {
		ttl = ttlSeconds
	}
	mgr := ha.NewManager(db, name, owner, 0)
	if ttl > 0 {
		mgr = ha.NewManager(db, name, owner, 0)
	}
	_ = ttl
	return &Guard{manager: mgr}
}

// AcquireLeadership attempts to become leader and stores the fencing token.
func (g *Guard) AcquireLeadership(ctx context.Context) (bool, error) {
	ok, tok, err := g.manager.Acquire(ctx)
	if err != nil {
		return false, err
	}
	if ok {
		g.token = tok
	}
	return ok, nil
}

// IsLeader reports current leadership.
func (g *Guard) IsLeader(ctx context.Context) (bool, error) {
	return g.manager.IsLeader(ctx)
}

// FencingToken returns the last acquired fencing token.
func (g *Guard) FencingToken() int64 { return g.token }

// CheckFencing validates an operation's token against the current leader token.
func (g *Guard) CheckFencing(ctx context.Context, token int64) error {
	leader, err := g.manager.IsLeader(ctx)
	if err != nil {
		return err
	}
	if !leader {
		return fmt.Errorf("not leader")
	}
	if token != 0 && token != g.token {
		return fmt.Errorf("stale fencing token")
	}
	return nil
}

// EnsureSchema creates the lease table.
func (g *Guard) EnsureSchema(ctx context.Context) error {
	return g.manager.EnsureSchema(ctx)
}

// Renew renews the lease.
func (g *Guard) Renew(ctx context.Context) (bool, error) {
	return g.manager.Renew(ctx)
}

// Release gives up leadership.
func (g *Guard) Release(ctx context.Context) error {
	return g.manager.Release(ctx)
}
