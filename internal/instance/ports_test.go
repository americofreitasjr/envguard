package instance

import (
	"errors"
	"net"
	"testing"
)

// T209 (teste da rc.12): a fixed port the system reserved (nobody can listen
// and nobody answers, as with the WSL's mirrored network on Windows) gives
// way to the reserve port; a free port, or one where a home answers, stays.
func TestT209PickPort(t *testing.T) {
	oldL, oldD := probeListen, probeDial
	t.Cleanup(func() { probeListen, probeDial = oldL, oldD })
	refused := errors.New("recusada")
	cases := []struct {
		name           string
		listenOK, dial bool
		want           int
	}{
		{"porta livre", true, false, 47613},
		{"outra home atende", false, true, 47613},
		{"porta reservada pelo sistema", false, false, 23613},
	}
	for _, c := range cases {
		probeListen = func(string) (net.Listener, error) {
			if c.listenOK {
				return net.Listen("tcp", "127.0.0.1:0")
			}
			return nil, refused
		}
		probeDial = func(string) (net.Conn, error) {
			if c.dial {
				a, b := net.Pipe()
				_ = b.Close()
				return a, nil
			}
			return nil, refused
		}
		if got := PickPort(47613, 23613); got != c.want {
			t.Errorf("%s: porta %d, esperada %d", c.name, got, c.want)
		}
	}
	if PickPort(0, 23613) != 0 || PickPort(47613, 0) != 47613 {
		t.Error("sem porta fixa ou sem reserva, nada muda")
	}
}

// The reserve ports and their control ports stay out of the ranges the
// systems hand out by themselves and apart from the main ones.
func TestAltPortsOutOfEphemeral(t *testing.T) {
	w, l := AltPorts()
	pw, pl := Ports()
	for _, p := range []int{w, l, ControlPort(w), ControlPort(l)} {
		if p <= 1024 || p >= 32768 {
			t.Errorf("porta reserva %d dentro de uma faixa do sistema", p)
		}
	}
	if w == l || w == pw || l == pl || ControlPort(w) == l {
		t.Errorf("portas reserva repetidas: %d %d", w, l)
	}
}
