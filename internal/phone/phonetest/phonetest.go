// Package phonetest plays the relay and the app of the phone in tests (doc
// 06 §39.5): a relay like relay/worker.js over TLS, and a phone with a
// software authenticator that pairs and answers notices.
package phonetest

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey/passkeytest"
	"github.com/americofreitasjr/envguard/internal/phone"
)

// Relay is a relay on an https test server.
type Relay struct {
	mu   sync.Mutex
	msgs map[string]string
	Srv  *httptest.Server
}

// NewRelay starts the relay; Close stops it.
func NewRelay() *Relay {
	r := &Relay{msgs: map[string]string{}}
	r.Srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		topic := strings.TrimPrefix(q.URL.Path, "/t/")
		r.mu.Lock()
		defer r.mu.Unlock()
		switch q.Method {
		case http.MethodPost:
			if q.Header.Get("Origin") != phone.Origin {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			b, _ := io.ReadAll(io.LimitReader(q.Body, 4097))
			if len(b) == 0 || len(b) > 4096 {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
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
	return r
}

func (r *Relay) Close()               { r.Srv.Close() }
func (r *Relay) URL() string          { return r.Srv.URL }
func (r *Relay) Client() *http.Client { return r.Srv.Client() }
func (r *Relay) relay() phone.Relay   { return phone.Relay{Base: r.Srv.URL, HTTP: r.Srv.Client()} }

// Phone is the app of the phone.
type Phone struct {
	Auth  *passkeytest.Authenticator
	Relay *Relay
	Name  string
	Key   []byte // of the requests, from the last pairing
	// Deny answers "Não fui eu" instead of approving.
	Deny bool
}

// New is a phone that answers through relay.
func New(relay *Relay, name string) *Phone {
	return &Phone{Auth: passkeytest.New(), Relay: relay, Name: name}
}

// offer opens the offer of code, and keeps the key of the requests.
func (p *Phone) offer(ctx context.Context, code string) (o phone.Offer, key []byte, err error) {
	topic, key, err := phone.CodeKeys(code)
	if err != nil {
		return o, nil, err
	}
	m, err := p.Relay.relay().Wait(ctx, topic, 10*time.Millisecond)
	if err != nil {
		return o, nil, err
	}
	b, err := phone.Open(key, topic, m)
	if err == nil {
		err = json.Unmarshal(b, &o)
	}
	p.Key = o.Key
	return o, key, err
}

// leave leaves msg in topic, encrypted with key.
func (p *Phone) leave(ctx context.Context, key []byte, topic string, msg []byte) error {
	m, err := phone.Seal(key, topic, msg)
	if err != nil {
		return err
	}
	return p.Relay.relay().Leave(ctx, topic, m)
}

// Pair takes the offer of code, creates the passkey on the site of the page
// and answers, as the app does after "Parear".
func (p *Phone) Pair(code string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	o, key, err := p.offer(ctx, code)
	if err != nil {
		return err
	}
	opts, _ := json.Marshal(map[string]any{"challenge": o.Challenge, "rp": map[string]string{"id": phone.RPID}, "user": map[string]string{"id": o.UserID}})
	reg := p.Auth.Create(string(opts), phone.Origin)
	ans, _ := json.Marshal(map[string]any{
		"reg": json.RawMessage(reg), "n": p.Name,
		"sub": map[string]any{"endpoint": "https://push.example/" + p.Name, "keys": map[string]string{"p256dh": "x", "auth": "y"}},
		"vk":  map[string]string{"pub": vapidPub, "priv": vapidPriv},
	})
	return p.leave(ctx, key, o.Topic, ans)
}

// Relink takes the offer of code and answers as the same phone with the app
// installed again: it signs with the passkey it has, for a new address of
// notices (doc 06 §45).
func (p *Phone) Relink(code string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	o, key, err := p.offer(ctx, code)
	if err != nil {
		return err
	}
	end := "https://push.example/" + p.Name + "-de-novo"
	h := sha256.Sum256([]byte("envguard-religar-1\n" + o.Challenge + "\n" + p.Relay.URL() + "\n" + end + "\nx\ny\n" + vapidPub))
	ans, _ := json.Marshal(map[string]any{
		"get": json.RawMessage(p.Auth.Sign(h[:], phone.RPID, phone.Origin)),
		"sub": map[string]any{"endpoint": end, "keys": map[string]string{"p256dh": "x", "auth": "y"}},
		"vk":  map[string]string{"pub": vapidPub, "priv": vapidPriv},
	})
	return p.leave(ctx, key, o.Topic, ans)
}

// Fictitious notice keys (valid sizes; they never reach a push service).
const (
	vapidPub  = "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8QcYP7DkM"
	vapidPriv = "_ZPZ1nN-kNNbB5lnKBtqgLM-5-ypZT4AB9RaVcxBtRg"
)

// Notice is what the phone shows.
type Notice struct {
	Op, Project, Env, Computer, Command, Folder string
	Partial                                     bool
}

// Sender delivers the notice to this phone, which answers it at once;
// seen receives what the phone showed.
func (p *Phone) Sender(seen chan<- Notice) phone.Sender {
	return func(ctx context.Context, payload []byte, sub *webpush.Subscription, _ keystore.Phone) error {
		if sub.Endpoint != "https://push.example/"+p.Name {
			return fmt.Errorf("aviso para outro celular: %s", sub.Endpoint)
		}
		var n struct {
			Op, Project, Env, Computer, Challenge, Topic string
		}
		var raw map[string]any
		if err := json.Unmarshal(payload, &raw); err != nil {
			return err
		}
		str := func(k string) string { s, _ := raw[k].(string); return s }
		n.Op, n.Project, n.Env, n.Computer, n.Challenge, n.Topic = str("o"), str("p"), str("e"), str("c"), str("ch"), str("t")
		if seen != nil {
			seen <- Notice{Op: n.Op, Project: n.Project, Env: n.Env, Computer: n.Computer, Command: str("m"), Folder: str("d"), Partial: raw["f"] == true}
		}
		ch, err := base64.RawURLEncoding.DecodeString(n.Challenge)
		if err != nil {
			return err
		}
		answer := `{"negar":true}`
		if !p.Deny {
			answer = string(p.Auth.Sign(ch, phone.RPID, phone.Origin))
		}
		key, _ := base64.RawURLEncoding.DecodeString(str("s"))
		go func() {
			if len(key) == 0 { // a phone paired before the messages were encrypted
				_ = p.Relay.relay().Leave(context.Background(), n.Topic, answer)
				return
			}
			_ = p.leave(context.Background(), key, n.Topic, []byte(answer))
		}()
		return nil
	}
}
