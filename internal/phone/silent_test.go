package phone

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey/passkeytest"
)

// relinkBody is the answer of the same phone, signed by signer.
func relinkBody(t *testing.T, r *fakeRelay, signer *passkeytest.Authenticator, o Offer) string {
	t.Helper()
	sub := webpush.Subscription{Endpoint: "https://web.push.apple.com/novo", Keys: webpush.Keys{P256dh: "x2", Auth: "y2"}}
	b, _ := json.Marshal(map[string]any{
		"get": json.RawMessage(signer.Sign(relinkChallenge(o.Challenge, r.srv.URL, sub, vapidPub), RPID, Origin)), "sub": sub,
		"vk": map[string]string{"pub": vapidPub, "priv": vapidPriv},
	})
	return string(b)
}

func offerOf(t *testing.T, r *fakeRelay, code string) Offer {
	t.Helper()
	var o Offer
	if err := json.Unmarshal([]byte(r.waitTopic(t, codeTopic(code))), &o); err != nil {
		t.Fatal(err)
	}
	return o
}

// T275 (doc 06 §45.2, the test of the rc.20): an answer that does not check
// is refused aloud, to the phone and to the screen of the computer; before,
// both waited for each other. The same code still pairs after it.
func TestT275RefusalIsSaid(t *testing.T) {
	r := newFakeRelay(t)
	a := passkeytest.New()
	old, err, _ := pair(t, r, a, Origin)
	if err != nil {
		t.Fatal(err)
	}
	p, err := StartPairing(context.Background(), r.relay(), "NOTE-ANA", []byte("usuario-do-computador"), []keystore.Phone{old}, nil)
	if err != nil {
		t.Fatal(err)
	}
	said := make(chan string, 4)
	p.Refused = func(why string) { said <- why }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := p.Wait(ctx, 5*time.Millisecond, func(*Paired) error { return nil })
		done <- err
	}()
	o := offerOf(t, r, p.Code)
	for _, c := range []struct{ body, why string }{
		{relinkBody(t, r, passkeytest.New(), o), RefusedKey},
		{`{"get":{"id":"x"}}`, RefusedAnswer},
	} {
		_ = r.relay().Leave(ctx, o.Topic, c.body)
		if m := r.waitTopic(t, o.Topic+"-ok"); m != `{"m":"`+c.why+`","ok":false}` {
			t.Fatalf("resposta ao celular: %s", m)
		}
		if w := <-said; w != c.why {
			t.Fatalf("o computador disse %q, queria %q", w, c.why)
		}
	}
	_ = r.relay().Leave(ctx, o.Topic, relinkBody(t, r, a, o))
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if m := r.waitTopic(t, o.Topic+"-ok"); m != `{"ok":true}` {
		t.Fatal(m)
	}
}

// T276 (doc 06 §45.2): the phone read the code just before it ended and
// answered after: the computer still listens.
func TestT276LateAnswer(t *testing.T) {
	oldLife, oldTime := codeWait, answerWait
	codeWait, answerWait = 60*time.Millisecond, 3*time.Second
	t.Cleanup(func() { codeWait, answerWait = oldLife, oldTime })
	r := newFakeRelay(t)
	shown := make(chan *Pairing, 8)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := Pair(ctx, r.relay(), "NOTE-ANA", []byte("u"), nil, nil, 5*time.Millisecond, time.Minute,
			func(p *Pairing) { shown <- p }, func(*Paired) error { return nil })
		done <- err
	}()
	p := <-shown
	time.Sleep(200 * time.Millisecond) // the life of the code has passed
	phoneSide(t, r, passkeytest.New(), p.Code, Origin)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a resposta atrasada ficou sem dono: os dois esperariam para sempre")
	}
}
