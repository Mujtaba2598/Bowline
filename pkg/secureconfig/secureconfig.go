// Package secureconfig provides reusable validation primitives.
package secureconfig

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
)

// Validator validates config values.
type Validator struct{}

// RequireNonEmpty checks a required field.
func (Validator) RequireNonEmpty(name, v string) error {
	if strings.TrimSpace(v) == "" {
		return fmt.Errorf("%s is required", name)
	}
	return nil
}

// MaxLen checks length.
func (Validator) MaxLen(name, v string, max int) error {
	if len(v) > max {
		return fmt.Errorf("%s exceeds max length", name)
	}
	return nil
}

// Enum checks allowed values.
func (Validator) Enum(name, v string, allowed []string) error {
	for _, a := range allowed {
		if a == v {
			return nil
		}
	}
	return fmt.Errorf("%s invalid value", name)
}

// RangeInt checks bounds.
func (Validator) RangeInt(name string, v, min, max int) error {
	if v < min || v > max {
		return fmt.Errorf("%s out of range", name)
	}
	return nil
}

// SafePath rejects traversal.
func (Validator) SafePath(p string) error {
	if strings.Contains(p, "..") {
		return errors.New("path traversal detected")
	}
	clean := filepath.Clean(p)
	if strings.HasPrefix(clean, "..") {
		return errors.New("unsafe path")
	}
	return nil
}

// FiniteFloat rejects NaN/Inf.
func (Validator) FiniteFloat(name string, v float64) error {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return fmt.Errorf("%s must be finite", name)
	}
	return nil
}

// OverflowSafeMul checks multiplication overflow.
func (Validator) OverflowSafeMul(a, b int64) (int64, error) {
	if a == 0 || b == 0 {
		return 0, nil
	}
	if a > math.MaxInt64/b || a < math.MinInt64/b {
		return 0, errors.New("overflow")
	}
	return a * b, nil
}
