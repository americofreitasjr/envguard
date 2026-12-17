//go:build !windows

package cli

// startHomeAt opens the home on path in this terminal. Only the Windows side
// is asked by the other one today (doc 06 §20.3).
func (a *App) startHomeAt(path string) int { return a.runHome(nil, path) }
