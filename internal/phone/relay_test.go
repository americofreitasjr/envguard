package phone

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey/passkeytest"
)

// seen keeps everything left in the relay.
func (r *fakeRelay) record() func() string {
	var all strings.Builder
	inner := r.srv.Config.Handler
	r.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		rec := httptest.NewRecorder()
		inner.ServeHTTP(rec, q)
		r.mu.Lock()
		all.WriteString(q.URL.Path + " " + rec.Body.String() + "\n")
		r.mu.Unlock()
		w.WriteHeader(rec.Code)
		_, _ = w.Write(rec.Body.Bytes())
	})
	return func() string { r.mu.Lock(); defer r.mu.Unlock(); return all.String() }
}

// T292 (doc 06 §49.2, R55): nothing readable goes through the relay, in the
// pairing, in the request and in the answer; the request found there still
// has the command.
func TestT292NothingReadableInRelay(t *testing.T) {
	r := newFakeRelay(t)
	all := r.record()
	a := passkeytest.New()
	ph, err, p := pair(t, r, a, Origin)
	if err != nil {
		t.Fatal(err)
	}
	r.openTopic(t, p.key, p.offer.Topic+"-ok")
	cfg := keystore.Config{Phones: []keystore.Phone{ph}, PhoneRelay: r.srv.URL, PasskeyUser: []byte("usuario-do-computador")}
	req := Request{Op: "Liberar os segredos?", Project: "loja-api", Env: "producao", Computer: "NOTE-ANA", Command: "npm start", Folder: "/home/ana/api", Challenge: challenge("pedido"), Expires: time.Now().Add(time.Minute)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan Decision, 1)
	go func() {
		d, _ := Ask(ctx, cfg, req, func(context.Context, []byte, *webpush.Subscription, keystore.Phone) error { return nil }, r.relay(), 5*time.Millisecond, nil)
		done <- d
	}()
	var n notice
	if err := json.Unmarshal([]byte(r.openTopic(t, ph.Key, PhoneTopic(ph))), &n); err != nil || n.Command != "npm start" || n.Folder != "/home/ana/api" || n.Partial {
		t.Fatalf("o pedido no retransmissor traz tudo: %+v %v", n, err)
	}
	key, _ := UserIDFrom(n.Key)
	// In clear, or with another key, the owner of the relay cannot even deny.
	_ = r.relay().Leave(ctx, n.Topic, `{"negar":true}`)
	time.Sleep(30 * time.Millisecond)
	r.answer(t, ph.Key, n.Topic, `{"negar":true}`)
	time.Sleep(30 * time.Millisecond)
	r.answer(t, key, n.Topic, string(a.Sign(req.Challenge, RPID, Origin)))
	if d := <-done; !d.Approved {
		t.Fatal("a resposta certa aprova")
	}
	log := all()
	if !strings.Contains(log, "1.") {
		t.Fatal("nada passou pelo retransmissor")
	}
	for _, word := range []string{"loja-api", "NOTE-ANA", "npm start", "iPhone", "producao", "Liberar", "push.apple", vapidPriv, b64(ph.Key), b64(ph.Passkey.ID), "signature", strings.ToLower(strings.ReplaceAll(p.Code, "-", "")), p.Code} {
		if strings.Contains(log, word) {
			t.Errorf("%q passou legível pelo retransmissor", word)
		}
	}
}

// T293 (doc 06 §49.2, R56): whoever keeps the relay cannot put a phone of
// their own in the place of the one that read the QR.
func TestT293SwappedPairing(t *testing.T) {
	r := newFakeRelay(t)
	p, err := StartPairing(context.Background(), r.relay(), "NOTE-ANA", []byte("u"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	// The best case for the attacker: they know even the offer, not the code.
	opts, _ := json.Marshal(map[string]any{"challenge": p.offer.Challenge, "rp": map[string]string{"id": RPID}, "user": map[string]string{"id": p.offer.UserID}})
	body, _ := json.Marshal(map[string]any{
		"reg": json.RawMessage(passkeytest.New().Create(string(opts), Origin)), "n": "intruso",
		"sub": map[string]any{"endpoint": "https://web.push.apple.com/abc", "keys": map[string]string{"p256dh": "x", "auth": "y"}},
		"vk":  map[string]string{"pub": vapidPub, "priv": vapidPriv},
	})
	good, _ := Seal(p.key, p.offer.Topic, body)
	otherTopic, _ := Seal(p.key, p.offer.Topic+"-ok", body)
	otherKey, _ := Seal(p.offer.Key, p.offer.Topic, body)
	changed := good[:len(good)/2] + "A" + good[len(good)/2+1:]
	if changed == good {
		changed = good[:len(good)/2] + "B" + good[len(good)/2+1:]
	}
	for name, m := range map[string]string{"em claro": string(body), "outra chave": otherKey, "outro tópico": otherTopic, "alterada": changed, "vazia": "1."} {
		_ = r.relay().Leave(context.Background(), p.offer.Topic, m)
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
		if _, err := p.Wait(ctx, 5*time.Millisecond, func(*Paired) error { t.Errorf("%s: pareou", name); return nil }); err == nil {
			t.Errorf("%s: aceita", name)
		}
		cancel()
	}
}

// T294 (doc 06 §49.2): a phone paired before answers in clear on the
// person's own relay; on the common one, nothing readable is left for it and
// a clear answer is worth nothing.
func TestT294OldPhone(t *testing.T) {
	r := newFakeRelay(t)
	a := passkeytest.New()
	ph, err, _ := pair(t, r, a, Origin)
	if err != nil {
		t.Fatal(err)
	}
	ph.Key = nil
	cfg := keystore.Config{Phones: []keystore.Phone{ph}, PhoneRelay: r.srv.URL, PasskeyUser: []byte("usuario-do-computador")}
	req := Request{Op: "Liberar os segredos?", Project: "loja-api", Challenge: challenge("pedido"), Expires: time.Now().Add(time.Minute)}
	ask := func() (Decision, notice, error) {
		var n notice
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		d, err := Ask(ctx, cfg, req, func(_ context.Context, b []byte, _ *webpush.Subscription, _ keystore.Phone) error {
			_ = json.Unmarshal(b, &n)
			return r.relay().Leave(ctx, n.Topic, string(a.Sign(req.Challenge, RPID, Origin)))
		}, r.relay(), 5*time.Millisecond, nil)
		return d, n, err
	}
	if d, n, err := ask(); err != nil || !d.Approved || n.Key != "" {
		t.Fatalf("retransmissor da pessoa: %+v %v", d, err)
	}
	if m := r.waitTopic(t, PhoneTopic(ph)); !strings.Contains(m, "loja-api") {
		t.Fatal(m)
	}
	CommonRelay = r.srv.URL
	t.Cleanup(func() { CommonRelay = "" })
	if d, n, err := ask(); err == nil || d.Approved || n.Key == "" {
		t.Fatalf("retransmissor comum: %+v %v", d, err)
	}
	if m, _ := r.relay().Take(context.Background(), PhoneTopic(ph)); m != "" {
		t.Fatalf("legível no retransmissor comum: %s", m)
	}
}

// T295 (doc 06 §49.3): the real worker, run by node over HTTP: this program
// pairs and asks through it; it deletes on delivery and at 5 minutes,
// refuses what is large or not from the page, and limits the calls.
func TestT295RelayWorker(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("sem node neste computador")
	}
	src, err := os.ReadFile(filepath.Join("..", "..", "relay", "worker.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "const ORIGIN = '"+Origin+"'") {
		t.Error("o retransmissor aceita só a página do celular")
	}
	worker := filepath.Join(t.TempDir(), "worker.mjs")
	if err := os.WriteFile(worker, src, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, node, filepath.Join("testdata", "relay_test.mjs"), worker).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	cmd := exec.CommandContext(ctx, node, filepath.Join("testdata", "relay_test.mjs"), worker, "servir")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	buf := make([]byte, 64)
	n, err := stdout.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	relay := Relay{Base: strings.TrimSpace(string(buf[:n]))}
	if err := relay.Check(ctx); err != nil {
		t.Fatal(err)
	}
	r := &fakeRelay{srv: &httptest.Server{URL: relay.Base}}
	r.srv.Config = &http.Server{}
	p, err := StartPairing(ctx, relay, "NOTE-ANA", []byte("u"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	go phoneSide(t, r, passkeytest.New(), p.Code, Origin)
	if ph, err := p.Wait(ctx, 20*time.Millisecond, func(*Paired) error { return nil }); err != nil || ph.Name != "iPhone da Ana" {
		t.Fatalf("pareamento pelo retransmissor de verdade: %v", err)
	}
}

// T296 (doc 06 §49.3): with the relay down or without quota, whoever asked
// hears why, once; nothing is approved.
func TestT296RelayDown(t *testing.T) {
	r := newFakeRelay(t)
	ph, err, _ := pair(t, r, passkeytest.New(), Origin)
	if err != nil {
		t.Fatal(err)
	}
	status := http.StatusTooManyRequests
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
	defer srv.Close()
	cfg := keystore.Config{Phones: []keystore.Phone{ph}, PhoneRelay: srv.URL}
	said := make(chan string, 16)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	d, err := Ask(ctx, cfg, Request{Challenge: challenge("x"), Expires: time.Now().Add(time.Minute), RelayDown: func(err error) { said <- err.Error() }},
		func(context.Context, []byte, *webpush.Subscription, keystore.Phone) error { return nil }, Relay{Base: srv.URL}, 5*time.Millisecond, nil)
	if err == nil || d.Approved {
		t.Fatal("aprovou sem o retransmissor")
	}
	if n := len(said); n != 2 { // on leaving the request, and on waiting
		t.Fatalf("avisos: %d", n)
	}
	if m := <-said; !strings.Contains(m, "limite de uso") {
		t.Error(m)
	}
}

// T297 (doc 06 §49.1): the test before the pairing says what is wrong.
func TestT297RelayCheck(t *testing.T) {
	old := keptWait
	keptWait = time.Millisecond
	t.Cleanup(func() { keptWait = old; CommonRelay = "" })
	ctx := context.Background()
	if err := newFakeRelay(t).relay().Check(ctx); err != nil {
		t.Fatal(err)
	}
	serve := func(post, get int) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
			if q.Method == http.MethodPost {
				w.WriteHeader(post)
				return
			}
			w.WriteHeader(get)
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	for _, c := range []struct {
		name, base, want string
	}{
		{"outro worker", serve(404, 404), "não é o retransmissor do EnvGuard"},
		{"sem armazenamento", serve(500, 500), "Falta o armazenamento"},
		{"não guarda", serve(200, 204), "não guardou a mensagem de teste"},
		{"sem cota", serve(429, 429), "limite de uso"},
		{"fora do ar", "http://127.0.0.1:1", "não respondeu"},
	} {
		if err := (Relay{Base: c.base}).Check(ctx); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if got := (Relay{Base: "https://x.invalid"}).explain(&net.DNSError{IsNotFound: true}).Error(); !strings.Contains(got, "O endereço x.invalid não existe") {
		t.Error(got)
	}
	CommonRelay = "http://127.0.0.1:1"
	if err := (Relay{Base: CommonRelay}).Check(ctx); err == nil || !strings.Contains(err.Error(), "O retransmissor do EnvGuard não respondeu") || strings.Contains(err.Error(), "127.0.0.1") {
		t.Error(err)
	}
	if ShortRelay(CommonRelay) != "" || ShortRelay("https://envguard-retransmissor.ana.workers.dev") != "ana" || ShortRelay("https://relay.exemplo.com.br") != "https://relay.exemplo.com.br" {
		t.Error("ShortRelay")
	}
}

// The app of the phone has the same common relay as this program.
func TestCommonRelayInApp(t *testing.T) {
	if !strings.Contains(string(PageFiles()["app.js"]), `var COMUM = "`+publishedRelay+`";`) {
		t.Fatal("COMUM do app.js e CommonRelay são diferentes")
	}
	if publishedRelay == "" {
		t.Fatal("esta versão não traz o retransmissor do EnvGuard")
	}
	if got, err := NormalizeRelay(publishedRelay); err != nil || got != publishedRelay {
		t.Fatal(got, err)
	}
}
