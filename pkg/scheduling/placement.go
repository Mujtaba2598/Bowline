package scheduling

import (
	"fmt"
	"sync"

	"github.com/Mujtaba2598/Bowline/pkg/scheduler"
)

// PlacementRequest is a scheduling request.
type PlacementRequest struct {
	Input          scheduler.Input
	IdempotencyKey string
}

// PlacementResult wraps scheduler.Result with metadata.
type PlacementResult struct {
	Result      scheduler.Result
	Explanation string
	Conflict    bool
}

// Engine serializes scheduling decisions.
type Engine struct {
	mu    sync.Mutex
	cache map[string]PlacementResult
}

// NewEngine creates a placement engine.
func NewEngine() *Engine {
	return &Engine{cache: map[string]PlacementResult{}}
}

// Place runs a scheduling decision under a mutex.
func (e *Engine) Place(req PlacementRequest) PlacementResult {
	e.mu.Lock()
	defer e.mu.Unlock()
	if req.IdempotencyKey != "" {
		if cached, ok := e.cache[req.IdempotencyKey]; ok {
			return cached
		}
	}
	res := scheduler.Schedule(req.Input)
	pr := PlacementResult{Result: res}
	if !res.Scheduled {
		pr.Conflict = true
		pr.Explanation = fmt.Sprintf("scheduling failed: %s", res.Reason)
	} else {
		pr.Explanation = fmt.Sprintf("placed on %s", res.Node)
	}
	if req.IdempotencyKey != "" {
		e.cache[req.IdempotencyKey] = pr
	}
	return pr
}

// Simulate runs placement without caching or mutating input (dry run).
func (e *Engine) Simulate(in scheduler.Input) PlacementResult {
	e.mu.Lock()
	defer e.mu.Unlock()
	res := scheduler.Schedule(in)
	pr := PlacementResult{Result: res}
	if !res.Scheduled {
		pr.Conflict = true
		pr.Explanation = res.Reason
	} else {
		pr.Explanation = fmt.Sprintf("simulation placed on %s", res.Node)
	}
	return pr
}
