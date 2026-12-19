package audit

import (
	"errors"
	"os"
	"sync"
	"time"
)

// lockWait is how long Append waits for another EnvGuard process (the home in
// the background, `envguard run` in the terminal) to finish writing.
var lockWait = 10 * time.Second

// ErrBusy: another process kept the audit busy for longer than lockWait.
var ErrBusy = errors.New("a auditoria está ocupada por outro processo do EnvGuard; tente de novo")

// inProcess orders the writers of this process; the file lock orders the
// processes. Reading the last hash and writing the new line happen under both,
// so two events never share the same prev.
var inProcess sync.Mutex

// lockFile holds the exclusive lock of path+".lock" until release is called.
func lockFile(path string) (release func(), err error) {
	inProcess.Lock()
	f, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		inProcess.Unlock()
		return nil, err
	}
	deadline := time.Now().Add(lockWait)
	for {
		busy, err := tryLock(f)
		if err != nil {
			f.Close()
			inProcess.Unlock()
			return nil, err
		}
		if !busy {
			break
		}
		if time.Now().After(deadline) {
			f.Close()
			inProcess.Unlock()
			return nil, ErrBusy
		}
		time.Sleep(5 * time.Millisecond)
	}
	return func() {
		_ = unlock(f)
		f.Close()
		inProcess.Unlock()
	}, nil
}
