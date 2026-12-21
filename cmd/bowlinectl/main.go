// Command bowlinectl is the Bowline command line client.
package main

import (
	"os"

	"github.com/Mujtaba2598/Bowline/internal/cli"
)

func main() {
	os.Exit(cli.Execute())
}
