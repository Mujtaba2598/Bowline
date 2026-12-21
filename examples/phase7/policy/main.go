package main

import (
	"fmt"
	"github.com/Mujtaba2598/Bowline/pkg/securitypolicy"
)

func main() {
	p := securitypolicy.Policy{
		Name:              "example",
		AllowPrivileged:   false,
		AllowedRuntimes:   []string{"process"},
		RequiredIsolation: "best-effort",
		NetworkMode:       "restricted",
		FilesystemMode:    "readonly",
		MaxCPU:            2000,
		MaxMemoryBytes:    512 * 1024 * 1024,
	}
	vr := securitypolicy.Validate(p)
	if vr.Valid {
		d := securitypolicy.Evaluate(p, "process", 1000, 256*1024*1024, false)
		fmt.Printf("allowed=%v reason=%s\n", d.Allowed, d.Reason)
	} else {
		fmt.Printf("invalid: %v\n", vr.Errors)
	}
}
