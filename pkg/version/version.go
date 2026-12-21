// Package version holds build information for Bowline binaries.
//
// Version, Commit and BuildDate are normally set at build time with
// -ldflags "-X ...". When a ldflag is not passed, this package falls back
// to the current source tree so development builds still report usable
// provenance instead of "unknown".
package version

import (
	"os/exec"
	"runtime"
	"time"
)

// These values are set at build time with -ldflags "-X ...".
var (
	// Version is the semantic version of this build.
	Version = "0.1.0-dev"
	// Commit is the git commit SHA of this build.
	Commit = ""
	// BuildDate is the RFC3339 build timestamp.
	BuildDate = ""
)

func gitCommit() string {
	out, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil || len(out) < 7 {
		return ""
	}
	return trim(out)
}

func fillBuildDate() string {
	out, err := exec.Command("git", "log", "-1", "--format=%cI").Output()
	if err != nil || len(out) < 20 {
		return time.Now().UTC().Format(time.RFC3339)
	}
	if t, err := time.Parse(time.RFC3339, trim(out)); err == nil {
		return t.Format(time.RFC3339)
	}
	return time.Now().UTC().Format(time.RFC3339)
}

func trim(b []byte) string {
	for i, c := range b {
		if c == '\n' || c == '\r' {
			return string(b[:i])
		}
	}
	return string(b)
}

// Info describes a running Bowline binary.
type Info struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"buildDate"`
	GoVersion string `json:"goVersion"`
	Platform  string `json:"platform"`
}

// Get returns the build information for this binary.
func Get() Info {
	commit := Commit
	if commit == "" {
		commit = gitCommit()
	}
	bd := BuildDate
	if bd == "" {
		bd = fillBuildDate()
	}
	return Info{
		Version:   Version,
		Commit:    commit,
		BuildDate: bd,
		GoVersion: runtime.Version(),
		Platform:  runtime.GOOS + "/" + runtime.GOARCH,
	}
}
