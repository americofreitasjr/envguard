//go:build !windows

package keyplace

import (
	"os"
	"os/user"
	"path/filepath"
	"runtime"
)

func removable() []Place {
	var bases []string
	if runtime.GOOS == "darwin" {
		bases = []string{"/Volumes"}
	} else if u, err := user.Current(); err == nil {
		bases = []string{filepath.Join("/media", u.Username), filepath.Join("/run/media", u.Username)}
	}
	return volumes(bases)
}

// volumes are the folders of bases, without links (/Volumes has one to the
// system disk).
func volumes(bases []string) []Place {
	var out []Place
	for _, b := range bases {
		entries, _ := os.ReadDir(b)
		for _, e := range entries {
			if e.IsDir() && e.Name()[0] != '.' {
				out = append(out, Place{Name: "Pendrive " + e.Name(), Path: filepath.Join(b, e.Name())})
			}
		}
	}
	return out
}

func fixed() []string { return nil }
