package main

import (
	"fmt"
	"github.com/Mujtaba2598/Bowline/pkg/rbac"
)

func main() {
	e := rbac.NewEngine()
	_ = e.AddBinding(rbac.Binding{Subject: "alice", Role: "developer", Scope: "default"})
	d := e.Authorize("alice", "workload", "write", "default")
	fmt.Printf("allowed=%v reason=%s\n", d.Allowed, d.Reason)
}
