// Package audit writes an append-only JSONL log with a hash chain.
// It must never receive secret values.
package audit

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/instance"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Event struct {
	Time      time.Time      `json:"time"`
	Type      string         `json:"type"`
	RequestID string         `json:"request_id,omitempty"`
	Fields    map[string]any `json:"fields,omitempty"`
	Prev      string         `json:"prev"`
	Hash      string         `json:"hash"`
}

type Log struct {
	path string
}

// MirrorEnabled copies each event to the OS log (Windows Event Log). Tests turn it off:
// Windows accepts events even from an unregistered source, so tests would pollute the real log.
var MirrorEnabled = true

func DefaultPath() (string, error) {
	if p := os.Getenv("ENVGUARD_AUDIT"); p != "" {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "windows":
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			base = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(base, instance.Folder("envguard"), "audit.jsonl"), nil
	case "darwin":
		return filepath.Join(home, "Library", "Logs", instance.Folder("envguard"), "audit.jsonl"), nil
	default:
		state := os.Getenv("XDG_STATE_HOME")
		if state == "" {
			state = filepath.Join(home, ".local", "state")
		}
		return filepath.Join(state, instance.Folder("envguard"), "audit.jsonl"), nil
	}
}

func Open(path string) *Log { return &Log{path: path} }

func (l *Log) Path() string { return l.path }

func hashEvent(ev Event) (string, error) {
	ev.Hash = ""
	b, err := json.Marshal(ev)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// lastHash is the hash of the last event in data, the content of the audit.
func lastHash(data []byte) (string, error) {
	lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
	last := lines[len(lines)-1]
	if strings.TrimSpace(last) == "" {
		return "", nil
	}
	var ev Event
	if err := json.Unmarshal([]byte(last), &ev); err != nil {
		return "", fmt.Errorf("auditoria corrompida na última linha: %w", err)
	}
	return ev.Hash, nil
}

func (l *Log) Append(typ, requestID string, fields map[string]any) error {
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return err
	}
	// Reading the last hash and writing the new line form one step, under an
	// exclusive lock on the file: without it, two processes write two events
	// with the same prev and the chain breaks for good.
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	release, err := lockAudit(f)
	if err != nil {
		return err
	}
	defer release()
	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}
	prev, err := lastHash(data)
	if err != nil {
		return err
	}
	// The hash is checked over the event read back from the file, where the
	// fields are a map (keys in order, structs flattened): hash that same form,
	// or a struct with keys out of alphabetical order breaks the chain.
	if fields != nil {
		raw, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		fields = map[string]any{}
		if err := json.Unmarshal(raw, &fields); err != nil {
			return err
		}
	}
	ev := Event{
		Time:      time.Now().UTC().Truncate(time.Millisecond),
		Type:      typ,
		RequestID: requestID,
		Fields:    fields,
		Prev:      prev,
	}
	if ev.Hash, err = hashEvent(ev); err != nil {
		return err
	}
	line, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	if _, err = f.Write(append(line, '\n')); err != nil {
		return err
	}
	if MirrorEnabled {
		mirror(line)
	}
	return nil
}

// Verify checks the hash chain and returns the number of valid events.
func Verify(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, err
	}
	content := strings.TrimSuffix(string(data), "\n")
	if content == "" {
		return 0, nil
	}
	count := 0
	expectedPrev := ""
	for i, line := range strings.Split(content, "\n") {
		lineNo := i + 1
		var ev Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return count, fmt.Errorf("linha %d: JSON inválido", lineNo)
		}
		if ev.Prev != expectedPrev {
			return count, fmt.Errorf("linha %d: encadeamento quebrado (evento removido ou reordenado)", lineNo)
		}
		h, err := hashEvent(ev)
		if err != nil {
			return count, err
		}
		if h != ev.Hash {
			return count, fmt.Errorf("linha %d: hash não confere (evento alterado)", lineNo)
		}
		expectedPrev = ev.Hash
		count++
	}
	return count, nil
}

func ReadAll(path string) ([]Event, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var events []Event
	for i, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var ev Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return nil, fmt.Errorf("linha %d: JSON inválido", i+1)
		}
		events = append(events, ev)
	}
	return events, nil
}
