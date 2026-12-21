package cli

import (
	"reflect"
	"testing"
)

func TestSplitCommand(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"sh -c 'echo hello world; sleep 1'", []string{"sh", "-c", "echo hello world; sleep 1"}},
		{`echo "a b" c`, []string{"echo", "a b", "c"}},
		{"one   two\tthree", []string{"one", "two", "three"}},
		{"", nil},
		{`echo a\ b`, []string{"echo", "a b"}},
	}
	for _, tc := range cases {
		if got := splitCommand(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("splitCommand(%q) = %#v, want %#v", tc.in, got, tc.want)
		}
	}
}

func TestParseQuantities(t *testing.T) {
	cpuCases := map[string]int64{"250m": 250, "1": 1000, "0.5": 500, "": 0}
	for in, want := range cpuCases {
		got, err := parseCPU(in)
		if err != nil || got != want {
			t.Errorf("parseCPU(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := parseCPU("lots"); err == nil {
		t.Errorf("parseCPU accepted invalid input")
	}
	memCases := map[string]int64{
		"64Mi": 64 << 20, "1Gi": 1 << 30, "512Ki": 512 << 10, "100M": 100_000_000, "1024": 1024, "": 0,
	}
	for in, want := range memCases {
		got, err := parseMemory(in)
		if err != nil || got != want {
			t.Errorf("parseMemory(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	if _, err := parseMemory("plenty"); err == nil {
		t.Errorf("parseMemory accepted invalid input")
	}
}

func TestHelpers(t *testing.T) {
	if ns, name := defaultNamespace("team/app"); ns != "team" || name != "app" {
		t.Errorf("defaultNamespace = %q, %q", ns, name)
	}
	if ns, name := defaultNamespace("app"); ns != "default" || name != "app" {
		t.Errorf("defaultNamespace = %q, %q", ns, name)
	}
	if got := truncate("abcdefgh", 5); got != "abcd…" {
		t.Errorf("truncate = %q", got)
	}
	if got := truncate("abc", 5); got != "abc" {
		t.Errorf("truncate short = %q", got)
	}
	if got := orDash(""); got != "-" {
		t.Errorf("orDash = %q", got)
	}
	m, err := kvMap([]string{"a=1", "b=two=2"})
	if err != nil || m["a"] != "1" || m["b"] != "two=2" {
		t.Errorf("kvMap = %v, %v", m, err)
	}
	if _, err := kvMap([]string{"novalue"}); err == nil {
		t.Errorf("kvMap accepted a pair without =")
	}
}
