// Package eventreliability provides idempotent event consumption helpers.
package eventreliability

import (
	"sync"
)

// Consumer tracks processed event IDs for at-least-once delivery with
// idempotent handling.
type Consumer struct {
	mu        sync.Mutex
	processed map[string]struct{}
}

// NewConsumer creates a consumer.
func NewConsumer() *Consumer {
	return &Consumer{processed: map[string]struct{}{}}
}

// Process runs fn only if the event id has not been processed. Returns
// true if fn was executed.
func (c *Consumer) Process(id string, fn func() error) (bool, error) {
	c.mu.Lock()
	if _, ok := c.processed[id]; ok {
		c.mu.Unlock()
		return false, nil
	}
	c.mu.Unlock()
	if err := fn(); err != nil {
		return false, err
	}
	c.mu.Lock()
	c.processed[id] = struct{}{}
	c.mu.Unlock()
	return true, nil
}

// IsProcessed reports whether an event was processed.
func (c *Consumer) IsProcessed(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.processed[id]
	return ok
}
