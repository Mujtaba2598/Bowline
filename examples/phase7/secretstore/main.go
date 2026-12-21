package main

import (
	"fmt"
	"github.com/Mujtaba2598/Bowline/pkg/secretstore"
)

func main() {
	b := secretstore.NewMemoryBackend()
	ref := secretstore.SecretRef{Namespace: "default", Name: "db"}
	_ = b.Put(ref, map[string]string{"password": "secret"})
	_ = ref
	fmt.Println(secretstore.NewSecretValue("secret"))
}
