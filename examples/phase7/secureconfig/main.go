package main

import (
	"fmt"
	"github.com/Mujtaba2598/Bowline/pkg/secureconfig"
)

func main() {
	v := secureconfig.Validator{}
	if err := v.RequireNonEmpty("name", "bowline"); err != nil {
		fmt.Println(err)
	}
	fmt.Println("config validated")
}
