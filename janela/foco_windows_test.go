package main

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// T335 (doc 06 §56): com a janela bloqueada pela caixa de escolher arquivo, o
// foco não chega ao Wails, que encerraria o programa; chega quando ela volta.
func TestT335FocusWhileDisabled(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	class, _ := windows.UTF16PtrFromString("STATIC")
	h, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), 0, 0x80000000, 0, 0, 10, 10, 0, 0, 0, 0)
	if h == 0 {
		t.Fatal(err)
	}
	defer user32.NewProc("DestroyWindow").Call(h)
	focus := 0
	_, _, _ = procSetWindowLong.Call(h, gwlpWndProc, windows.NewCallback(func(h, msg, w, l uintptr) uintptr {
		if msg == wmSetFocus {
			focus++
		}
		r, _, _ := procDefWindow.Call(h, msg, w, l)
		return r
	}))
	if ownWindow("Static") == 0 {
		t.Fatal("a janela do próprio programa não foi achada")
	}
	guardWindow(h)
	send, enable := user32.NewProc("SendMessageW"), user32.NewProc("EnableWindow")
	_, _, _ = send.Call(h, wmSetFocus, 0, 0)
	if focus != 1 {
		t.Fatalf("o foco normal não chegou (%d)", focus)
	}
	_, _, _ = enable.Call(h, 0)
	_, _, _ = send.Call(h, wmSetFocus, 0, 0)
	if focus != 1 {
		t.Fatal("o foco chegou com a janela bloqueada")
	}
	_, _, _ = enable.Call(h, 1)
	var m [64]byte
	peek := user32.NewProc("PeekMessageW")
	asked, _, _ := peek.Call(uintptr(unsafe.Pointer(&m[0])), h, wmFocusAgain, wmFocusAgain, 1)
	if asked == 0 {
		t.Fatal("o foco não volta depois que a janela é liberada")
	}
}
