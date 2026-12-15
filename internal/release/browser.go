package release

import (
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

func DefaultOpenBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		if isWSL() {
			if lookPath("wslview") {
				cmd = exec.Command("wslview", url)
			} else {
				cmd = exec.Command("explorer.exe", url)
			}
		} else {
			cmd = exec.Command("xdg-open", url)
		}
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	cmd.Stdin = nil
	return cmd.Start()
}

func isWSL() bool {
	if os.Getenv("WSL_DISTRO_NAME") != "" {
		return true
	}
	b, err := os.ReadFile("/proc/version")
	return err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft")
}

func lookPath(file string) bool {
	_, err := exec.LookPath(file)
	return err == nil
}
