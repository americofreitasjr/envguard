package main

import (
	"os"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/cli"
	"github.com/americofreitasjr/envguard/internal/install"
	"github.com/americofreitasjr/envguard/internal/instance"
	"github.com/americofreitasjr/envguard/internal/winmode"
)

var version = "0.1.0-dev"

// windowMode is set in envguardw.exe (doc 06 §27.6) with
// -ldflags "-H windowsgui -X main.windowMode=1": the same code, without a
// terminal.
var windowMode = ""

func main() {
	cli.Version = version
	instance.SetWhere(install.Current().Name()) // in the title of every page (issue #17)
	if windowMode != "" {
		os.Exit(runWindow(os.Args[1:]))
	}
	os.Exit((&cli.App{Stdin: os.Stdin, Stdout: os.Stdout, Stderr: os.Stderr}).Main(os.Args[1:]))
}

// runWindow runs envguardw.exe: what would go to the terminal goes to
// home.log, next to the audit, and the errors to a message box.
func runWindow(args []string) int {
	winmode.Enable()
	path, _ := audit.DefaultPath()
	out := winmode.Open(path)
	code := (&cli.App{Stdin: strings.NewReader(""), Stdout: out, Stderr: out, Window: true}).Main(args)
	out.Finish(code)
	return code
}
