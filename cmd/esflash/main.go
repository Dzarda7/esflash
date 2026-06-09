package main

import (
	"os"

	"github.com/Dzarda7/esflash/internal/cli"
)

func main() {
	if err := cli.Execute(); err != nil {
		os.Exit(1)
	}
}
