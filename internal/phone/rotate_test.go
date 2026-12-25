package phone

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey/passkeytest"
)

// T241 (doc 06 §40.3): while the screen waits, a new code comes before the
// current one ends; a code already shown still pairs until its own end, and
// the phone is saved once.
func TestT241CodeRenews(t *testing.T) {
	r := newFakeRelay(t)
	a := passkeytest.New()
	var mu sync.Mutex
	var shown []string
	enough := make(chan struct{})
	show := func(p *Pairing) {
		mu.Lock()
		defer mu.Unlock()
		shown = append(shown, p.Code)
		if len(shown) == 2 {
			close(enough)
		}
		if !p.Expires().After(time.Now()) {
			t.Error("o código já nasce vencido")
		}
	}
	saves := 0
	save := func(*Paired) error { mu.Lock(); saves++; mu.Unlock(); return nil }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	type res struct {
		ph  keystore.Phone
		err error
	}
	out := make(chan res, 1)
	go func() {
		ph, err := Pair(ctx, r.relay(), "NOTE-ANA", []byte("usuario"), nil, nil, 5*time.Millisecond, 60*time.Millisecond, show, save)
		out <- res{ph, err}
	}()
	<-enough
	mu.Lock()
	first, second := shown[0], shown[1]
	mu.Unlock()
	if first == second {
		t.Fatal("o QR novo precisa de outro código")
	}
	// The phone read the first QR before it changed.
	phoneSide(t, r, a, first, Origin)
	got := <-out
	if got.err != nil || got.ph.Name != "iPhone da Ana" || saves != 1 {
		t.Fatalf("pareamento pelo código anterior: %+v %v (salvo %d vezes)", got.ph, got.err, saves)
	}

	// Nothing answers: ends with the context, nothing saved.
	short, stop := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer stop()
	if _, err := Pair(short, r.relay(), "NOTE-ANA", []byte("u"), nil, nil, 5*time.Millisecond, 30*time.Millisecond, nil,
		func(*Paired) error { t.Error("nada a salvar"); return nil }); err == nil {
		t.Fatal("sem celular, o pareamento acaba sem erro")
	}
}

// T242 (doc 06 §40.3, R43): the request is also left in the topic of each
// phone, which the app reads when it opens; the topic comes from the
// passkey ID; "Mandar de novo" sends the notice and the topic again. The
// request never carries a value.
func TestT242RequestInPhoneTopic(t *testing.T) {
	r := newFakeRelay(t)
	a := passkeytest.New()
	ph, err, _ := pair(t, r, a, Origin)
	if err != nil {
		t.Fatal(err)
	}
	topic := PhoneTopic(ph)
	if !strings.HasPrefix(topic, "c-") || len(topic) != 34 || PhoneTopic(keystore.Phone{Passkey: keystore.Passkey{ID: []byte("outra")}}) == topic {
		t.Fatalf("tópico do celular: %q", topic)
	}
	cfg := keystore.Config{Phones: []keystore.Phone{ph}, PhoneRelay: r.srv.URL, PasskeyUser: []byte("usuario-do-computador")}
	req := Request{Op: "Liberar os segredos?", Project: "loja-api", Env: "dev", Computer: "NOTE-ANA", Challenge: challenge("pedido"), Expires: time.Now().Add(time.Minute)}
	var mu sync.Mutex
	pushes := 0
	send := func(context.Context, []byte, *webpush.Subscription, keystore.Phone) error {
		mu.Lock()
		pushes++
		mu.Unlock()
		return nil
	}
	again := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan Decision, 1)
	go func() {
		d, _ := Ask(ctx, cfg, req, send, r.relay(), 5*time.Millisecond, again)
		done <- d
	}()
	var n notice
	if err := json.Unmarshal([]byte(r.openTopic(t, ph.Key, topic)), &n); err != nil || n.Project != "loja-api" || n.Topic == "" || len(n.Creds) != 1 {
		t.Fatalf("pedido no tópico do celular: %+v %v", n, err)
	}
	again <- struct{}{}
	if m := r.openTopic(t, ph.Key, topic); !strings.Contains(m, n.Topic) {
		t.Fatal("Mandar de novo deixa o mesmo pedido no tópico")
	}
	mu.Lock()
	p := pushes
	mu.Unlock()
	if p != 2 {
		t.Fatalf("avisos enviados: %d, queria 2", p)
	}
	// The app answers the request it found in the topic, as from the notice.
	key, _ := UserIDFrom(n.Key)
	r.answer(t, key, n.Topic, string(a.Sign(req.Challenge, RPID, Origin)))
	if d := <-done; !d.Approved {
		t.Fatal("o pedido achado no tópico aprova como o do aviso")
	}
	cancel()
}
