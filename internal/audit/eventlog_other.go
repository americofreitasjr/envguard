//go:build !windows

package audit

import "errors"

// EventSource is the Windows Event Log source name (unused elsewhere).
const EventSource = "EnvGuard"

func mirror([]byte) {}

func InstallEventSource() error {
	return errors.New("o Event Log só existe no Windows")
}

const EventLogSupported = false
