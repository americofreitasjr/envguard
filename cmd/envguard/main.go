package main

import (
	"os"

	"github.com/americofreitasjr/envguard/internal/cli"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/instance"
)

var version = "0.1.0-dev"

func main() {
	cli.Version = version
	instance.SetWhere(install.Current().Name()) // in the title of every page (issue #17)
	os.Exit((&cli.App{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}).Main(os.Args[1:]))
}
