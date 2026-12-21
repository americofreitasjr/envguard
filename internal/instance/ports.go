package instance

import (
	"net"
	"strconv"
	"time"
)

// Porta reserva (teste da rc.12, 21/12/2026). With the WSL's mirrored
// network, Windows reserves for the WSL a block of ports that no Windows
// program can listen on (on the author's computer, 44620–48715, which holds
// 47613–47616 and the control ports 47713–47716), and nothing answers there.
// The home then had no fixed port: "open the page again", home --fechar and
// the update in the same window did not work. A home whose fixed port cannot
// be used, with nobody answering on it, uses the reserve port instead
// (PickPort), out of the ranges that systems hand out by themselves (Linux
// 32768–60999, Windows 49152–65535).

// AltPorts are the reserve ports of the home on Windows and in WSL; the
// control ports are 100 above (ControlPort).
func AltPorts() (windows, wsl int) {
	if test {
		return 23615, 23616
	}
	return 23613, 23614
}

// Replaced in tests.
var (
	probeListen = func(addr string) (net.Listener, error) { return net.Listen("tcp", addr) }
	probeDial   = func(addr string) (net.Conn, error) { return net.DialTimeout("tcp", addr, 500*time.Millisecond) }
)

// PickPort is the fixed port this computer lets the home use: primary when
// it can be listened on, or when something answers there (another home, to
// be opened again); alt when nothing can listen on primary and nothing
// answers there (a port the system reserved). Every process of the
// installation picks the same, so the second `envguard` finds the home.
func PickPort(primary, alt int) int {
	if primary <= 0 || alt <= 0 {
		return primary
	}
	addr := "127.0.0.1:" + strconv.Itoa(primary)
	if l, err := probeListen(addr); err == nil {
		_ = l.Close()
		return primary
	}
	if c, err := probeDial(addr); err == nil {
		_ = c.Close()
		return primary
	}
	return alt
}
