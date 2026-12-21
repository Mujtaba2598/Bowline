// Package supplychain provides dependency inventory and SBOM helpers.
package supplychain

import (
	"encoding/json"
	"fmt"
)

// Dependency is a module dependency.
type Dependency struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	License string `json:"license,omitempty"`
}

// SBOM is a minimal SBOM.
type SBOM struct {
	Format     string       `json:"format"`
	Components []Dependency `json:"components"`
}

// NewSBOM creates an SBOM.
func NewSBOM(deps []Dependency) SBOM {
	return SBOM{Format: "bowline-sbom-v1", Components: deps}
}

// ToJSON serializes.
func (s SBOM) ToJSON() (string, error) {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// VerifyModule runs go mod verify if available (documentation only).
func VerifyModuleNote() string {
	return "run 'go mod verify' and 'go mod tidy' in a reviewed environment"
}

var _ = fmt.Sprintf
