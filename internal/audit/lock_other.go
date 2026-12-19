//go:build !unix && !windows

package audit

import "os"

// Systems without file locks (wasm, plan9): only the lock inside the process.
func tryLock(*os.File) (bool, error) { return false, nil }

func unlock(*os.File) error { return nil }
