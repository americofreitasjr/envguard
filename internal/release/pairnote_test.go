package release

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/phone/phonetest"
)

// T275 (doc 06 §45.2): a phone whose passkey this computer does not know is
// refused on the QR page too, which keeps waiting.
func TestT275PageSaysRefusal(t *testing.T) {
	r := phonetest.NewRelay()
	defer r.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pages := make(chan string, 1)
	done := make(chan error, 1)
	go func() {
		done <- PhonePairing{Relay: r.URL(), HTTP: r.Client(), UserID: []byte("u"), Computer: "NOTE-ANA", Out: io.Discard, Poll: 5 * time.Millisecond,
			Phones:      []keystore.Phone{{Name: "iPhone da Ana", Passkey: keystore.Passkey{ID: []byte("a-chave-de-antes")}}},
			OpenBrowser: func(u string) error { pages <- u; return nil },
			Save:        func(*phone.Paired) error { t.Error("nada a salvar"); return nil }}.Run(ctx)
	}()
	u := <-pages
	state := func() (s pairState) {
		resp, err := http.Get(u + "/estado")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		_ = json.NewDecoder(resp.Body).Decode(&s)
		return s
	}
	if err := phonetest.New(r, "iPhone da Ana").Relink(state().Code); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(3 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if s := state(); strings.Contains(s.Note, "não conhece") && s.Waiting {
			break
		} else if time.Now().After(end) {
			t.Fatalf("a tela não disse nada: %+v", s)
		}
	}
	cancel()
	if err := <-done; err == nil || errors.Is(err, ErrPairingCanceled) {
		t.Fatal(err)
	}
}
