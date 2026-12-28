package main

import (
	"os"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// While a dialog of the system is open (choosing a file, for one), Windows
// keeps our window disabled, and may still give it the focus. Wails then asks
// WebView2 to take the focus, WebView2 refuses, and Wails ends the whole
// program with os.Exit(1), without a word (wails#6745). Until Wails fixes it,
// the window does not see a focus that comes while it is disabled; it gets it
// when it is enabled again.

const (
	wmSetFocus   = 0x0007
	wmEnable     = 0x000A
	wmFocusAgain = 0x8000 + 0x5E6 // WM_APP + ours
	gwlpWndProc  = ^uintptr(3)    // -4
)

var (
	user32            = windows.NewLazySystemDLL("user32.dll")
	procCallWindow    = user32.NewProc("CallWindowProcW")
	procDefWindow     = user32.NewProc("DefWindowProcW")
	procGetFocus      = user32.NewProc("GetFocus")
	procGetWindowLong = user32.NewProc("GetWindowLongPtrW")
	procIsEnabled     = user32.NewProc("IsWindowEnabled")
	procPostMessage   = user32.NewProc("PostMessageW")
	procSetWindowLong = user32.NewProc("SetWindowLongPtrW")
)

// guardFocus protects the window of this program. It runs once, when the
// window already exists.
func guardFocus() {
	if h := ownWindow("wailsWindow"); h != 0 {
		guardWindow(uintptr(h))
	}
}

// guardWindow puts focusGuard before the window procedure of h.
func guardWindow(h uintptr) {
	next, _, _ := procGetWindowLong.Call(h, gwlpWndProc)
	if next == 0 {
		return
	}
	var pending atomic.Bool
	call := func(h, msg, w, l uintptr) uintptr {
		r, _, _ := procCallWindow.Call(next, h, msg, w, l)
		return r
	}
	proc := windows.NewCallback(func(h, msg, w, l uintptr) uintptr {
		switch uint32(msg) {
		case wmSetFocus:
			if on, _, _ := procIsEnabled.Call(h); on == 0 {
				pending.Store(true)
				r, _, _ := procDefWindow.Call(h, msg, w, l)
				return r
			}
		case wmEnable:
			r := call(h, msg, w, l)
			if w != 0 && pending.Swap(false) {
				_, _, _ = procPostMessage.Call(h, wmFocusAgain, 0, 0)
			}
			return r
		case wmFocusAgain:
			on, _, _ := procIsEnabled.Call(h)
			if f, _, _ := procGetFocus.Call(); on != 0 && f == h {
				call(h, wmSetFocus, 0, 0)
			}
			return 0
		}
		return call(h, msg, w, l)
	})
	_, _, _ = procSetWindowLong.Call(h, gwlpWndProc, proc)
}

// ownWindow is the window of this process with the given class; 0 when none.
func ownWindow(class string) windows.HWND {
	var found windows.HWND
	cb := windows.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
		var pid uint32
		_, _ = windows.GetWindowThreadProcessId(h, &pid)
		if int(pid) != os.Getpid() {
			return 1
		}
		var name [64]uint16
		n, _ := windows.GetClassName(h, &name[0], int32(len(name)))
		if windows.UTF16ToString(name[:n]) != class {
			return 1
		}
		found = h
		return 0
	})
	_ = windows.EnumWindows(cb, unsafe.Pointer(nil))
	return found
}
