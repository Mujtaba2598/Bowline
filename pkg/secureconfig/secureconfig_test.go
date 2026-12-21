package secureconfig

import (
	"math"
	"testing"
)

func TestRequireNonEmpty(t *testing.T) {
	v := Validator{}
	if err := v.RequireNonEmpty("name", ""); err == nil {
		t.Fatal("expected error")
	}
	if err := v.RequireNonEmpty("name", "bowline"); err != nil {
		t.Fatal("unexpected")
	}
}

func TestMaxLen(t *testing.T) {
	v := Validator{}
	if err := v.MaxLen("name", "abcde", 3); err == nil {
		t.Fatal("expected error")
	}
	if err := v.MaxLen("name", "abc", 5); err != nil {
		t.Fatal("unexpected")
	}
}

func TestEnum(t *testing.T) {
	v := Validator{}
	if err := v.Enum("mode", "read", []string{"read", "write"}); err == nil {
		// ok
	}
	if err := v.Enum("mode", "bad", []string{"read", "write"}); err == nil {
		t.Fatal("expected error")
	}
}

func TestRangeInt(t *testing.T) {
	v := Validator{}
	if err := v.RangeInt("num", 5, 1, 10); err == nil {
		// ok
	}
	if err := v.RangeInt("num", 15, 1, 10); err == nil {
		t.Fatal("expected error")
	}
	if err := v.RangeInt("num", 0, 1, 10); err == nil {
		t.Fatal("expected error for 0")
	}
}

func TestSafePath(t *testing.T) {
	v := Validator{}
	if err := v.SafePath("/safe/path"); err != nil {
		t.Fatal("expected ok")
	}
	if err := v.SafePath("/../etc/passwd"); err == nil {
		t.Fatal("expected error")
	}
	if err := v.SafePath("..\\..\\windows"); err == nil {
		t.Fatal("expected error")
	}
}

func TestFiniteFloat(t *testing.T) {
	v := Validator{}
	if err := v.FiniteFloat("x", 1.5); err == nil {
		// ok
	}
	if err := v.FiniteFloat("x", math.NaN()); err == nil {
		t.Fatal("expected error")
	}
	if err := v.FiniteFloat("x", math.Inf(1)); err == nil {
		t.Fatal("expected error")
	}
}

func TestOverflowSafeMul(t *testing.T) {
	v := Validator{}
	if _, err := v.OverflowSafeMul(1<<40, 1<<40); err == nil {
		t.Fatal("expected overflow")
	}
	if n, _ := v.OverflowSafeMul(2, 3); n != 6 {
		t.Fatal("expected 6")
	}
}
