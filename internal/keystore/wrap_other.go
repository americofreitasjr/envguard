//go:build !windows

package keystore

import (
	"bytes"
	"errors"
)

// On non-Windows systems the file is protected only by its 0600 permission.
const plainMagic = "EGPLAIN1"

func wrap(data []byte) ([]byte, error) {
	return append([]byte(plainMagic), data...), nil
}

func unwrap(data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, []byte(plainMagic)) {
		return nil, errors.New("formato desconhecido")
	}
	return data[len(plainMagic):], nil
}

// inUse: here a file is read and replaced at the same time without error.
func inUse(error) bool { return false }
