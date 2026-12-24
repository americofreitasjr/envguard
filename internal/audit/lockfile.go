package audit

import "os"

// TryLockFile takes the exclusive lock of the file at path, created empty,
// without waiting. ok is false when another process has it. The lock ends
// with the process, even one that is killed; release also removes the file.
func TryLockFile(path string) (release func(), ok bool, err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	busy, err := tryLock(f)
	if err != nil || busy {
		f.Close()
		return nil, false, err
	}
	return func() {
		gone := os.Remove(path) == nil // Windows only removes a closed file
		_ = unlock(f)
		f.Close()
		if !gone {
			_ = os.Remove(path)
		}
	}, true, nil
}
