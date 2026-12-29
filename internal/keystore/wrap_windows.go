//go:build windows

package keystore

import (
	"bytes"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

const windowsMagic = "EGDPAPI1"

// inUse: another program is reading or replacing the file right now.
func inUse(err error) bool {
	return errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_LOCK_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)
}

func toBlob(b []byte) *windows.DataBlob {
	if len(b) == 0 {
		return &windows.DataBlob{}
	}
	return &windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
}

// copyAndFree copies the DPAPI output before releasing it with LocalFree.
func copyAndFree(b *windows.DataBlob) []byte {
	if b.Data == nil {
		return nil
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(b.Data)))
	out := make([]byte, b.Size)
	copy(out, unsafe.Slice(b.Data, b.Size))
	return out
}

func wrap(data []byte) ([]byte, error) {
	var out windows.DataBlob
	if err := windows.CryptProtectData(toBlob(data), nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	return append([]byte(windowsMagic), copyAndFree(&out)...), nil
}

func unwrap(data []byte) ([]byte, error) {
	if !bytes.HasPrefix(data, []byte(windowsMagic)) {
		return nil, errors.New("formato desconhecido")
	}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(toBlob(data[len(windowsMagic):]), nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	return copyAndFree(&out), nil
}
