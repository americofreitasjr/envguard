package keyplace

import (
	"golang.org/x/sys/windows"
)

func drivesOf(kind uint32) []string {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var out []string
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, err := windows.UTF16PtrFromString(root)
		if err == nil && windows.GetDriveType(p) == kind {
			out = append(out, root)
		}
	}
	return out
}

func removable() []Place {
	var out []Place
	for _, root := range drivesOf(windows.DRIVE_REMOVABLE) {
		p, _ := windows.UTF16PtrFromString(root)
		var label [windows.MAX_PATH + 1]uint16
		// An empty card reader has a letter but no volume.
		if windows.GetVolumeInformation(p, &label[0], uint32(len(label)), nil, nil, nil, nil, 0) != nil {
			continue
		}
		name := "Pendrive"
		if l := windows.UTF16ToString(label[:]); l != "" {
			name += " " + l
		}
		out = append(out, Place{Name: name + " (" + root[:2] + ")", Path: root})
	}
	return out
}

func fixed() []string { return drivesOf(windows.DRIVE_FIXED) }
