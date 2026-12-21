// Package consistency provides idempotency and safe-retry helpers.
package consistency

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

// IdempotencyKey derives a stable key from operation inputs.
func IdempotencyKey(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:16])
}

// IsSerializationError reports whether err is a retryable serialization
// failure. Only these errors may be retried; others must not be retried
// automatically.
func IsSerializationError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "serialization") ||
		strings.Contains(msg, "deadlock") ||
		strings.Contains(msg, "could not serialize")
}

// Retryable wraps an operation with safe retries on serialization errors only.
func Retryable(attempts int, fn func() error) error {
	if attempts < 1 {
		attempts = 1
	}
	var last error
	for i := 0; i < attempts; i++ {
		err := fn()
		if err == nil {
			return nil
		}
		last = err
		if !IsSerializationError(err) {
			return err
		}
	}
	return last
}

var ErrNotIdempotent = errors.New("operation is not idempotent")
