package main

import (
	"fmt"
	"github.com/Mujtaba2598/Bowline/pkg/securityaudit"
)

func main() {
	w := securityaudit.NewInMemoryWriter()
	e := securityaudit.NewEvent(securityaudit.CategoryAuth, "alice", "login", "auth", "default", "success", "ok")
	_ = w.Write(&e)
	fmt.Printf("events=%d\n", len(w.Events()))
}
