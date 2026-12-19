//go:build !windows

package winmode

import (
	"fmt"
	"os"
	"os/exec"
)

// MessageBox has no window outside Windows: the text goes to stderr.
func MessageBox(title, text string) { fmt.Fprintf(os.Stderr, "%s: %s\n", title, text) }

func hideConsole(*exec.Cmd) {}
