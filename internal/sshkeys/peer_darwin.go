package sshkeys

import (
	"net"

	"golang.org/x/sys/unix"
)

// peerPID is the process on the other end, told by the system.
func peerPID(c net.Conn) (int, error) {
	raw, err := c.(*net.UnixConn).SyscallConn()
	if err != nil {
		return 0, err
	}
	var pid int
	var e error
	if err := raw.Control(func(fd uintptr) { pid, e = unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID) }); err != nil {
		return 0, err
	}
	return pid, e
}
