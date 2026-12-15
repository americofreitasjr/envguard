//go:build windows

package audit

import "golang.org/x/sys/windows/svc/eventlog"

// EventSource is the Windows Event Log source name. Registering it requires admin once.
const EventSource = "EnvGuard"

// mirror copies an audit line to the Windows Event Log (Application). Clearing that
// log requires admin, so the copy survives an agent deleting audit.jsonl. Best effort.
// Windows accepts events even from a source that was never registered (the message then
// gets a "description not found" prefix); register it with `envguard eventlog install`.
func mirror(line []byte) {
	l, err := eventlog.Open(EventSource)
	if err != nil {
		return
	}
	defer l.Close()
	_ = l.Info(1, string(line))
}

// InstallEventSource registers the event source. Must run as administrator.
func InstallEventSource() error {
	return eventlog.InstallAsEventCreate(EventSource, eventlog.Error|eventlog.Warning|eventlog.Info)
}

const EventLogSupported = true
