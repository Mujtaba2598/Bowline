// Package secretstore provides an additive secrets abstraction.
package secretstore

import (
	"errors"
	"fmt"
	"sync"
)

// SecretRef references a secret.
type SecretRef struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Key       string `json:"key"`
	Version   string `json:"version,omitempty"`
}

// SecretValue wraps a sensitive value and redacts it.
type SecretValue struct {
	value string
}

// NewSecretValue creates a wrapped value.
func NewSecretValue(v string) SecretValue { return SecretValue{value: v} }

// Value returns the raw value (use carefully).
func (s SecretValue) Value() string { return s.value }

func (s SecretValue) String() string                { return "[REDACTED]" }
func (s SecretValue) GoString() string              { return "[REDACTED]" }
func (s SecretValue) Format(f fmt.State, verb rune) { fmt.Fprint(f, "[REDACTED]") }

// Backend is a secret storage backend.
type Backend interface {
	Get(ref SecretRef) (map[string]SecretValue, error)
	Put(ref SecretRef, data map[string]string) error
	Delete(ref SecretRef) error
}

// MemoryBackend is an in-memory backend for tests.
type MemoryBackend struct {
	mu   sync.RWMutex
	data map[string]map[string]string
}

// NewMemoryBackend creates a memory backend.
func NewMemoryBackend() *MemoryBackend {
	return &MemoryBackend{data: map[string]map[string]string{}}
}

func key(ref SecretRef) string { return ref.Namespace + "/" + ref.Name }

func (m *MemoryBackend) Get(ref SecretRef) (map[string]SecretValue, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	d, ok := m.data[key(ref)]
	if !ok {
		return nil, errors.New("secret not found")
	}
	out := map[string]SecretValue{}
	for k, v := range d {
		out[k] = NewSecretValue(v)
	}
	return out, nil
}

func (m *MemoryBackend) Put(ref SecretRef, data map[string]string) error {
	if ref.Name == "" {
		return errors.New("name required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := map[string]string{}
	for k, v := range data {
		cp[k] = v
	}
	m.data[key(ref)] = cp
	return nil
}

func (m *MemoryBackend) Delete(ref SecretRef) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key(ref))
	return nil
}

// Redact replaces secret values in text.
func Redact(text string, values []string) string {
	for _, v := range values {
		if v == "" {
			continue
		}
		text = replaceAll(text, v, "[REDACTED]")
	}
	return text
}

func replaceAll(s, old, new string) string {
	// simple
	result := ""
	for {
		i := indexOf(s, old)
		if i < 0 {
			result += s
			break
		}
		result += s[:i] + new
		s = s[i+len(old):]
	}
	return result
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
