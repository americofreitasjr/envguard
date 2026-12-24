package setup

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/phone/phonetest"
)

// T266: the time limit counts from the last action; a setup in progress does
// not expire in the hands of the person.
func TestT266ExpiresOnlyIdle(t *testing.T) {
	start := time.Now()
	_, err := run(t, &Server{Timeout: 400 * time.Millisecond}, func(h *harness) {
		for i := 0; i < 5; i++ {
			time.Sleep(200 * time.Millisecond)
			h.get()
		}
	})
	if err != ErrExpired || time.Since(start) < 1200*time.Millisecond {
		t.Fatalf("expirou em %v: %v", time.Since(start), err)
	}
}

// T265: after the page goes to the home, the setup's server keeps answering
// until the home ends: the window watches it.
func TestT265ServerStaysUntilHomeEnds(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	ended := make(chan struct{})
	var page string
	noFollow := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	srv := &Server{Now: func() time.Time { return now }, HomeNext: true, Ended: ended, Next: func(context.Context) string { return "http://127.0.0.1:9/h/x" }}
	if _, err := run(t, srv, func(h *harness) {
		page = h.page
		enrollTOTP(t, h, now)
		h.post("recovery", url.Values{"action": {"finish"}})
		resp, err := noFollow.Get(h.page + "/seguir")
		if err != nil || resp.StatusCode != http.StatusSeeOther {
			t.Errorf("/seguir: %v %v", resp, err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(page)
	up := func() bool {
		c, err := net.DialTimeout("tcp", u.Host, time.Second)
		if err == nil {
			c.Close()
		}
		return err == nil
	}
	time.Sleep(300 * time.Millisecond)
	if !up() {
		t.Fatal("o servidor do setup parou com o EnvGuard aberto: a janela fecharia")
	}
	close(ended)
	for i := 0; up(); i++ {
		if i > 100 {
			t.Fatal("o servidor do setup não parou com o fim do EnvGuard")
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// T267: a wrong address of the relay is named in the error, apart from one
// that exists and does not answer.
func TestT267RelayErrorNamesAddress(t *testing.T) {
	relay := phonetest.NewRelay()
	addr := relay.URL()
	c := relay.Client()
	relay.Close()
	_, err := run(t, &Server{Phone: &PhoneSetup{HTTP: c, Page: "-", Poll: 10 * time.Millisecond}}, func(h *harness) {
		h.post("choose", url.Values{"method": {"celular"}})
		if _, p := h.post("celular", url.Values{"retransmissor": {addr}}); !strings.Contains(p, strings.TrimPrefix(addr, "https://")+" não respondeu") {
			t.Error("o erro não diz o endereço")
		}
		h.post("cancel", nil)
	})
	if !IsCanceled(err) {
		t.Fatal(err)
	}
	if got := relayError("https://x.invalid", &net.DNSError{IsNotFound: true}).Error(); !strings.Contains(got, "O endereço x.invalid não existe") {
		t.Error(got)
	}
}
