//go:build !windows

package main

// guardFocus is only needed on Windows.
func guardFocus() {}
