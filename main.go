package main

import (
	"os"

	"github.com/linaking/loremd/internal/cli"
)

func main() {
	if err := cli.NewRoot().Execute(); err != nil {
		os.Exit(1)
	}
}
