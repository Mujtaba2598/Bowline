// Package workqueue implements the bounded, deduplicating, rate-limited work
// queue used by Bowline controllers.
package workqueue

import (
	"context"
	"sync"
	"time"
)

// Queue is a deduplicating work queue with exponential per-key backoff.
type Queue struct {
	mu      sync.Mutex
	pending map[string]time.Time // key -> time when it becomes ready
	order   []string             // FIFO insertion order
	retries map[string]int
	closed  bool
	wake    chan struct{}

	baseDelay time.Duration
	maxDelay  time.Duration
}

// New creates a queue with exponential backoff from baseDelay to maxDelay.
func New(baseDelay, maxDelay time.Duration) *Queue {
	if baseDelay <= 0 {
		baseDelay = 50 * time.Millisecond
	}
	if maxDelay <= 0 {
		maxDelay = 30 * time.Second
	}
	return &Queue{
		pending:   map[string]time.Time{},
		retries:   map[string]int{},
		wake:      make(chan struct{}, 1),
		baseDelay: baseDelay,
		maxDelay:  maxDelay,
	}
}

func (q *Queue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Add enqueues key for immediate processing. Duplicate keys are coalesced.
func (q *Queue) Add(key string) {
	q.AddAfter(key, 0)
}

// AddAfter enqueues key to become ready after d.
func (q *Queue) AddAfter(key string, d time.Duration) {
	ready := time.Now().Add(d)
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	if old, ok := q.pending[key]; ok {
		// Keep the earliest ready time but do not duplicate the entry.
		if ready.Before(old) {
			q.pending[key] = ready
		}
	} else {
		q.pending[key] = ready
		q.order = append(q.order, key)
	}
	q.signal()
}

// AddRateLimited enqueues key after an exponential backoff based on the
// number of consecutive failures for that key.
func (q *Queue) AddRateLimited(key string) {
	q.mu.Lock()
	q.retries[key]++
	n := q.retries[key]
	delay := q.baseDelay
	for i := 1; i < n && delay < q.maxDelay; i++ {
		delay *= 2
	}
	if delay > q.maxDelay {
		delay = q.maxDelay
	}
	q.mu.Unlock()
	q.AddAfter(key, delay)
}

// Forget resets the failure counter for key. Call it after a successful
// reconcile.
func (q *Queue) Forget(key string) {
	q.mu.Lock()
	delete(q.retries, key)
	q.mu.Unlock()
}

// Len returns the number of queued keys.
func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.pending)
}

// ShutDown stops the queue. Blocked Get calls return shutdown=true.
func (q *Queue) ShutDown() {
	q.mu.Lock()
	if !q.closed {
		q.closed = true
		close(q.wake)
	}
	q.mu.Unlock()
}

// Get blocks until a key is ready or ctx is cancelled. When shutdown is true
// the queue is closed and the caller must stop.
func (q *Queue) Get(ctx context.Context) (key string, shutdown bool) {
	for {
		q.mu.Lock()
		if q.closed {
			q.mu.Unlock()
			return "", true
		}
		now := time.Now()
		var earliest time.Time
		var found bool
		for _, k := range q.order {
			ready, ok := q.pending[k]
			if !ok {
				continue
			}
			if !found || ready.Before(earliest) {
				earliest = ready
				found = true
			}
		}
		if found && !earliest.After(now) {
			// Pick the first ready key in FIFO order.
			for i, k := range q.order {
				ready, ok := q.pending[k]
				if ok && !ready.After(now) {
					delete(q.pending, k)
					q.order = append(q.order[:i], q.order[i+1:]...)
					q.mu.Unlock()
					return k, false
				}
			}
		}
		var wait time.Duration
		if found {
			wait = time.Until(earliest)
			if wait < time.Millisecond {
				wait = time.Millisecond
			}
		}
		q.mu.Unlock()

		if !found {
			select {
			case <-ctx.Done():
				return "", true
			case <-q.wake:
			}
			continue
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return "", true
		case <-q.wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}
