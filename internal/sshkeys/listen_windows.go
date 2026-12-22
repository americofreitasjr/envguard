package sshkeys

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net"
	"os"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// pipeListener is the agent's named pipe: only this account opens it, only
// from this computer, and nobody created one with the same name before. One
// goroutine (run) owns the handles.
type pipeListener struct {
	name  string
	sa    *windows.SecurityAttributes
	conns chan net.Conn

	mu     sync.Mutex
	stop   windows.Handle // event set by Close; 0 after run ended
	closed chan struct{}
	ended  bool
}

func listen() (net.Listener, string, func(), error) {
	fail := errors.New("não foi possível preparar a conexão nesta conta")
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return nil, "", nil, fail
	}
	id := "envguard-ssh-" + hex.EncodeToString(b)
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, "", nil, fail
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return nil, "", nil, fail
	}
	sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(*sa))
	stop, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, "", nil, fail
	}
	l := &pipeListener{name: `\\.\pipe\` + id, sa: sa, stop: stop, conns: make(chan net.Conn), closed: make(chan struct{})}
	first, err := l.create(windows.FILE_FLAG_FIRST_PIPE_INSTANCE)
	if err != nil {
		_ = windows.CloseHandle(stop)
		return nil, "", nil, fail
	}
	go l.run(first, stop)
	// ssh reads a backslash as an escape; Windows takes the slashes.
	return l, "//./pipe/" + id, func() {}, nil
}

func (l *pipeListener) create(extra uint32) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(l.name)
	if err != nil {
		return 0, err
	}
	return windows.CreateNamedPipe(name, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED|extra,
		windows.PIPE_TYPE_BYTE|windows.PIPE_REJECT_REMOTE_CLIENTS, 4, 16<<10, 16<<10, 0, l.sa)
}

func (l *pipeListener) run(h, stop windows.Handle) {
	defer func() {
		l.mu.Lock()
		l.stop = 0
		_ = windows.CloseHandle(stop)
		l.mu.Unlock()
		close(l.conns)
	}()
	for h != 0 {
		if err := l.wait(h, stop); err != nil {
			_ = windows.CloseHandle(h)
			return
		}
		next, err := l.create(0)
		if err != nil {
			next = 0
		}
		c := &pipeConn{File: os.NewFile(uintptr(h), "agente"), h: h}
		select {
		case l.conns <- c:
		case <-l.closed:
			_ = c.Close()
		}
		h = next
	}
}

func (l *pipeListener) Accept() (net.Conn, error) {
	c, ok := <-l.conns
	if !ok {
		return nil, net.ErrClosed
	}
	return c, nil
}

// wait blocks until a program opens the pipe or the listener closes.
func (l *pipeListener) wait(h, stop windows.Handle) error {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(ev)
	ov := &windows.Overlapped{HEvent: ev}
	err = windows.ConnectNamedPipe(h, ov)
	if err == nil || errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		return nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return err
	}
	n, err := windows.WaitForMultipleObjects([]windows.Handle{ev, stop}, false, windows.INFINITE)
	if err == nil && n == windows.WAIT_OBJECT_0 {
		var got uint32
		return windows.GetOverlappedResult(h, ov, &got, false)
	}
	_ = windows.CancelIoEx(h, ov)
	var got uint32
	_ = windows.GetOverlappedResult(h, ov, &got, true) // ov must outlive the I/O
	return net.ErrClosed
}

func (l *pipeListener) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.ended {
		l.ended = true
		close(l.closed)
		if l.stop != 0 {
			_ = windows.SetEvent(l.stop)
		}
	}
	return nil
}

func (l *pipeListener) Addr() net.Addr { return pipeAddr(l.name) }

type pipeAddr string

func (pipeAddr) Network() string  { return "pipe" }
func (a pipeAddr) String() string { return string(a) }

type pipeConn struct {
	*os.File
	h windows.Handle
}

func (c *pipeConn) LocalAddr() net.Addr                { return pipeAddr("agente") }
func (c *pipeConn) RemoteAddr() net.Addr               { return pipeAddr("ssh") }
func (c *pipeConn) SetDeadline(t time.Time) error      { return c.File.SetDeadline(t) }
func (c *pipeConn) SetReadDeadline(t time.Time) error  { return c.File.SetReadDeadline(t) }
func (c *pipeConn) SetWriteDeadline(t time.Time) error { return c.File.SetWriteDeadline(t) }

// peerPID is the process on the other end, told by the system.
func peerPID(c net.Conn) (int, error) {
	var pid uint32
	if err := windows.GetNamedPipeClientProcessId(c.(*pipeConn).h, &pid); err != nil {
		return 0, err
	}
	return int(pid), nil
}
