package phone

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/passkey/passkeytest"
)

// The same text and result as in testdata/app_test.js: the app and the
// computer make the same challenge.
func TestRelinkChallengeLikeTheApp(t *testing.T) {
	sub := webpush.Subscription{Endpoint: "https://push.example/ana", Keys: webpush.Keys{P256dh: "x", Auth: "y"}}
	if got := hex.EncodeToString(relinkChallenge("AAAA", "https://r", sub, "PUB")); got != relinkVector {
		t.Fatalf("%s", got)
	}
}

const relinkVector = "13b8b537ecea3c5b370c6b0524ec7f5803d5b4039c667139d32dd1cdd2a91a92"

// T270 (doc 06 §45, R52): a phone already paired signs with its passkey and
// only its address for notices changes. A signature of the challenge itself
// (what a request asks), of another address, by another passkey, or with no
// phone paired is ignored; the offer has the names, never the IDs.
func TestT270Relink(t *testing.T) {
	r := newFakeRelay(t)
	a := passkeytest.New()
	old, err, _ := pair(t, r, a, Origin)
	if err != nil {
		t.Fatal(err)
	}
	user := []byte("usuario-do-computador")
	newSub := webpush.Subscription{Endpoint: "https://web.push.apple.com/novo", Keys: webpush.Keys{P256dh: "x2", Auth: "y2"}}

	try := func(known []keystore.Phone, signer *passkeytest.Authenticator, ch func(o Offer) []byte) (*Paired, error) {
		p, err := StartPairing(context.Background(), r.relay(), "NOTE-ANA", user, known, nil)
		if err != nil {
			t.Fatal(err)
		}
		raw := r.waitTopic(t, codeTopic(p.Code))
		var o Offer
		if err := json.Unmarshal([]byte(raw), &o); err != nil {
			t.Fatal(err)
		}
		if len(known) > 0 && (len(o.Phones) != 1 || o.Phones[0] != "iPhone da Ana" || strings.Contains(raw, b64(known[0].Passkey.ID)) || strings.Contains(raw, PhoneTopic(known[0]))) {
			t.Fatalf("a oferta leva só o nome: %s", raw)
		}
		ans, _ := json.Marshal(map[string]any{
			"get": json.RawMessage(signer.Sign(ch(o), RPID, Origin)), "sub": newSub,
			"vk": map[string]string{"pub": vapidPub, "priv": vapidPriv},
		})
		_ = r.relay().Leave(context.Background(), o.Topic, string(ans))
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		var got *Paired
		_, err = p.Wait(ctx, 5*time.Millisecond, func(pd *Paired) error { got = pd; return nil })
		if err == nil && !strings.Contains(r.waitTopic(t, o.Topic+"-ok"), "true") {
			t.Error("o celular deveria saber que religou")
		}
		return got, err
	}
	right := func(o Offer) []byte { return relinkChallenge(o.Challenge, r.srv.URL, newSub, vapidPub) }
	known := []keystore.Phone{old}

	got, err := try(known, a, right)
	if err != nil || !got.Again || got.Phone.Name != old.Name || string(got.Phone.Passkey.ID) != string(old.Passkey.ID) || !strings.Contains(string(got.Phone.Subscription), "/novo") {
		t.Fatalf("o mesmo celular: %+v %v", got, err)
	}
	raw := func(o Offer) []byte { b, _ := UserIDFrom(o.Challenge); return b }
	if _, err := try(known, a, raw); err == nil {
		t.Error("a assinatura do desafio cru valeria também para um pedido")
	}
	other := func(o Offer) []byte {
		s := newSub
		s.Endpoint = "https://web.push.apple.com/de-outro"
		return relinkChallenge(o.Challenge, r.srv.URL, s, vapidPub)
	}
	if _, err := try(known, a, other); err == nil {
		t.Error("o endereço dos avisos não pode mudar no caminho")
	}
	if _, err := try(known, passkeytest.New(), right); err == nil {
		t.Error("outra passkey não religa")
	}
	if _, err := try(nil, a, right); err == nil {
		t.Error("sem celular pareado, não há o que religar")
	}
}

// A new phone waits for the approval (Later): it is told only by Answer, and
// a refusal reaches it.
func TestPairedAnswersLater(t *testing.T) {
	r := newFakeRelay(t)
	p, err := StartPairing(context.Background(), r.relay(), "NOTE-ANA", []byte("u"), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	go phoneSide(t, r, passkeytest.New(), p.Code, Origin)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	var got *Paired
	_, err = p.Wait(ctx, 5*time.Millisecond, func(pd *Paired) error { pd.Later = true; got = pd; return nil })
	cancel() // the deadline of the pairing passed: the answer still goes
	if err != nil || got.Again {
		t.Fatal(got, err)
	}
	if m, _ := r.relay().Take(context.Background(), p.offer.Topic+"-ok"); m != "" {
		t.Fatalf("avisou antes da aprovação: %s", m)
	}
	got.Answer(false)
	if m := r.waitTopic(t, p.offer.Topic+"-ok"); m != `{"ok":false}` {
		t.Fatal(m)
	}
}
