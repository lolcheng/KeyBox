package main

import (
	"fmt"
	"os"

	"keybox/internal/cli"
)

func main() {
	if err := cli.Run(os.Args[1:], os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "keybox:", err)
		os.Exit(1)
	}
}
