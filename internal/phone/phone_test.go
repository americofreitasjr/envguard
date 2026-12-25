package phone

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey/passkeytest"
)

// fakeRelay plays relay/worker.js: POST only from the origin of
// the page, GET takes and deletes.
type fakeRelay struct {
	mu   sync.Mutex
	msgs map[string]string
	srv  *httptest.Server
}

func newFakeRelay(t *testing.T) *fakeRelay {
	r := &fakeRelay{msgs: map[string]string{}}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		topic := strings.TrimPrefix(q.URL.Path, "/t/")
		if !validTopic(topic) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		switch q.Method {
		case http.MethodPost:
			if q.Header.Get("Origin") != Origin {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			b, _ := io.ReadAll(q.Body)
			r.msgs[topic] = string(b)
		case http.MethodGet:
			m, ok := r.msgs[topic]
			if !ok {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			delete(r.msgs, topic)
			_, _ = io.WriteString(w, m)
		}
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *fakeRelay) relay() Relay { return Relay{Base: r.srv.URL, HTTP: r.srv.Client()} }

// waitTopic waits for a message the program left (as the phone would).
func (r *fakeRelay) waitTopic(t *testing.T, topic string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	m, err := r.relay().Wait(ctx, topic, 5*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// offer opens the offer of code, as the app does: also the key of the pairing.
func (r *fakeRelay) offer(t *testing.T, code string) (Offer, []byte) {
	t.Helper()
	topic, key, err := CodeKeys(code)
	if err != nil {
		t.Fatal(err)
	}
	var o Offer
	if err := json.Unmarshal([]byte(r.openTopic(t, key, topic)), &o); err != nil {
		t.Fatal(err)
	}
	return o, key
}

// openTopic waits for a message of topic encrypted with key.
func (r *fakeRelay) openTopic(t *testing.T, key []byte, topic string) string {
	t.Helper()
	b, err := Open(key, topic, r.waitTopic(t, topic))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// answer leaves body in topic, encrypted with key.
func (r *fakeRelay) answer(t *testing.T, key []byte, topic, body string) {
	t.Helper()
	m, err := Seal(key, topic, []byte(body))
	if err == nil {
		err = r.relay().Leave(context.Background(), topic, m)
	}
	if err != nil {
		t.Error(err)
	}
}

const vapidPub = "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8QcYP7DkM"
const vapidPriv = "_ZPZ1nN-kNNbB5lnKBtqgLM-5-ypZT4AB9RaVcxBtRg"

// phoneSide plays the app of the phone: reads the offer with the code,
// creates the passkey on the site of the page and answers.
func phoneSide(t *testing.T, r *fakeRelay, a *passkeytest.Authenticator, code, origin string) {
	o, key := r.offer(t, code)
	opts, _ := json.Marshal(map[string]any{"challenge": o.Challenge, "rp": map[string]string{"id": RPID}, "user": map[string]string{"id": o.UserID}})
	reg := a.Create(string(opts), origin)
	ans, _ := json.Marshal(map[string]any{
		"reg": json.RawMessage(reg), "n": "  iPhone   da Ana ",
		"sub": map[string]any{"endpoint": "https://web.push.apple.com/abc", "keys": map[string]string{"p256dh": "x", "auth": "y"}},
		"vk":  map[string]string{"pub": vapidPub, "priv": vapidPriv},
	})
	r.answer(t, key, o.Topic, string(ans))
}

func pair(t *testing.T, r *fakeRelay, a *passkeytest.Authenticator, origin string) (keystore.Phone, error, *Pairing) {
	t.Helper()
	userID := []byte("usuario-do-computador")
	p, err := StartPairing(context.Background(), r.relay(), "NOTE-ANA · Windows", userID, nil, func() time.Time { return time.Unix(1_800_000_000, 0) })
	if err != nil {
		t.Fatal(err)
	}
	go phoneSide(t, r, a, p.Code, origin)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var saved keystore.Phone
	ph, err := p.Wait(ctx, 5*time.Millisecond, func(pd *Paired) error { saved = pd.Phone; return nil })
	if err == nil && saved.Name != ph.Name {
		t.Fatal("Save não recebeu o celular")
	}
	return ph, err, p
}

// T234: pairing gives a phone whose passkey is of the site of the page;
// a passkey made on another site does not pair.
func TestT234Pairing(t *testing.T) {
	r := newFakeRelay(t)
	a := passkeytest.New()
	ph, err, p := pair(t, r, a, Origin)
	if err != nil {
		t.Fatal(err)
	}
	if ph.Name != "iPhone da Ana" || ph.Passkey.Kind != keystore.PasskeyPhoneApp || ph.VAPIDPrivate != vapidPriv || len(ph.Passkey.PublicKey) == 0 {
		t.Fatalf("%+v", ph)
	}
	if !strings.HasPrefix(p.Link(), PageURL+"#r=") || !strings.Contains(p.Link(), "&c="+p.Code) {
		t.Error(p.Link())
	}
	if ok := r.openTopic(t, p.key, p.offer.Topic+"-ok"); !strings.Contains(ok, "ok") {
		t.Error("o celular deveria saber que foi pareado")
	}

	// Another site (an adulterated copy of the page elsewhere).
	if _, err, _ := pair(t, r, passkeytest.New(), "https://outro.github.io"); err == nil {
		t.Error("passkey de outra origem não pode parear")
	}
}

func challenge(s string) []byte { h := sha256.Sum256([]byte(s)); return h[:] }

// T235: only a signature of exactly the open request approves; another
// request's signature, another site or garbage are ignored; "não fui eu"
// denies; without an answer, the deadline ends it and nothing is approved.
func TestT235Ask(t *testing.T) {
	r := newFakeRelay(t)
	a := passkeytest.New()
	ph, err, _ := pair(t, r, a, Origin)
	if err != nil {
		t.Fatal(err)
	}
	cfg := keystore.Config{Phones: []keystore.Phone{ph}, PhoneRelay: r.srv.URL, PasskeyUser: []byte("usuario-do-computador")}
	req := Request{Op: "Liberar os segredos?", Project: "loja-api", Env: "dev", Computer: "NOTE-ANA", Challenge: challenge("pedido 1"), Expires: time.Now().Add(time.Minute)}

	run := func(answers ...func(n notice) string) (Decision, error) {
		send := func(_ context.Context, payload []byte, sub *webpush.Subscription, p keystore.Phone) error {
			var n notice
			if err := json.Unmarshal(payload, &n); err != nil || sub.Endpoint != "https://web.push.apple.com/abc" || p.VAPIDPublic != vapidPub {
				t.Errorf("aviso: %s %v", payload, err)
			}
			if n.Project != "loja-api" || n.Challenge != b64(req.Challenge) || len(n.Creds) != 1 {
				t.Errorf("aviso: %+v", n)
			}
			go func() {
				for _, ans := range answers {
					key, _ := UserIDFrom(n.Key)
					r.answer(t, key, n.Topic, ans(n))
					time.Sleep(30 * time.Millisecond)
				}
			}()
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
		defer cancel()
		return Ask(ctx, cfg, req, send, r.relay(), 5*time.Millisecond, nil)
	}
	sign := func(ch []byte, origin string) func(notice) string {
		return func(notice) string { return string(a.Sign(ch, RPID, origin)) }
	}
	d, err := run(func(notice) string { return "lixo" }, sign(challenge("outro pedido"), Origin), sign(req.Challenge, "https://outro.github.io"), sign(req.Challenge, Origin))
	if err != nil || !d.Approved || d.Phone.Name != "iPhone da Ana" {
		t.Fatalf("assinatura certa depois das erradas: %+v %v", d, err)
	}
	d, err = run(func(notice) string { return `{"negar":true}` })
	if err != nil || d.Approved {
		t.Fatalf("não fui eu: %+v %v", d, err)
	}
	d, err = run(sign(challenge("outro pedido"), Origin))
	if !errors.Is(err, context.DeadlineExceeded) || d.Approved {
		t.Fatalf("sem resposta válida: %+v %v", d, err)
	}
	// No phone reached, neither by the notice nor by its topic: says so at
	// once.
	failing := func(context.Context, []byte, *webpush.Subscription, keystore.Phone) error { return errors.New("410") }
	down := Relay{Base: "https://127.0.0.1:1", HTTP: r.srv.Client()}
	if _, err := Ask(context.Background(), cfg, req, failing, down, time.Millisecond, nil); !errors.Is(err, ErrNotSent) {
		t.Fatal(err)
	}
}

func TestRelayAddress(t *testing.T) {
	for in, want := range map[string]string{
		"ana-silva": "https://envguard-retransmissor.ana-silva.workers.dev",
		"https://envguard-retransmissor.ana.workers.dev/": "https://envguard-retransmissor.ana.workers.dev",
		"https://relay.exemplo.com.br":                    "https://relay.exemplo.com.br",
		"envguard-s13-relay.ana.workers.dev":              "https://envguard-s13-relay.ana.workers.dev",
	} {
		if got, err := NormalizeRelay(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "http://ana.workers.dev", "https://x.dev/?a=1", "ftp://x", "https://u@x.dev"} {
		if _, err := NormalizeRelay(bad); err == nil {
			t.Errorf("%q deveria falhar", bad)
		}
	}
	c, err := NewCode()
	if err != nil || len(c) != 24 || c[4] != '-' || strings.ContainsAny(c, "01ILO") {
		t.Error(c, err)
	}
}
