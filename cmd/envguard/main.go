package main

import (
	"os"

	"github.com/americofreitasjr/envguard/internal/cli"
)

var version = "0.1.0-dev"

func main() {
	cli.Version = version
	os.Exit((&cli.App{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}).Main(os.Args[1:]))
}
