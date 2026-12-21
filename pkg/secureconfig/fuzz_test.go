package secureconfig

import "testing"

func FuzzSafePath(f *testing.F) {
	f.Add("/safe/path")
	f.Add("../etc/passwd")
	f.Fuzz(func(t *testing.T, p string) {
		_ = Validator{}.SafePath(p)
	})
}
