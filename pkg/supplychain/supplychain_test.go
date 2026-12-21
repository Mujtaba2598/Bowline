package supplychain

import "testing"

func TestSBOMSerialization(t *testing.T) {
	s := NewSBOM([]Dependency{{Name: "go", Version: "1.27.5", License: "BSD-3-Clause"}})
	j, err := s.ToJSON()
	if err != nil || len(j) == 0 {
		t.Fatalf("err=%v len=%d", err, len(j))
	}
}
