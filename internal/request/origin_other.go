//go:build !linux

package request

func currentOrigin() []string { return nil }
