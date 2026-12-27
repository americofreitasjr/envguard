package phone

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/americofreitasjr/envguard/internal/keystore"
)

// T268, T259 (doc 06 §43): the real app.js, run by node (present in the CI).
func TestT268PhoneAppBehavior(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("sem node neste computador")
	}
	dir := t.TempDir()
	for name, b := range PageFiles() {
		if strings.HasSuffix(name, ".js") || strings.HasSuffix(name, ".html") {
			if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	topic, key, err := CodeKeys("ABCD-2345-EFGH-6789-JKMN")
	if err != nil {
		t.Fatal(err)
	}
	fromHere, err := Seal(key, topic, []byte("canario do computador"))
	if err != nil {
		t.Fatal(err)
	}
	// With what each published version sends (T309): the page is one for all.
	for _, c := range contracts(t) {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		out, err := exec.CommandContext(ctx, node, filepath.Join("testdata", "app_test.js"), dir, relinkVector, fromHere, c).CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("%s: %v\n%s", filepath.Base(c), err, out)
		}
	}
}

// T258 (doc 06 §43, R49): for a phone paired before the messages were
// encrypted (T294), the notice has the command and the folder; the copy the
// owner of the relay can read has neither, and says there is more to see.
func TestT258RelayCopyHasNoCommand(t *testing.T) {
	r := newFakeRelay(t)
	p := keystore.Phone{Name: "iPhone da Ana", Subscription: []byte(`{"endpoint":"https://push.example/x"}`)}
	p.Passkey.ID = []byte("credencial-de-teste")
	var payload []byte
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, _ = Ask(ctx, keystore.Config{Phones: []keystore.Phone{p}, PhoneRelay: r.srv.URL},
		Request{Op: "Liberar os segredos?", Project: "loja-api", Command: "echo canario-comando", Folder: "/home/ana/canario-pasta", Challenge: []byte("x"), Expires: time.Now().Add(time.Minute)},
		func(_ context.Context, b []byte, _ *webpush.Subscription, _ keystore.Phone) error {
			payload = b
			return nil
		}, r.relay(), 5*time.Millisecond, nil)
	if !strings.Contains(string(payload), "canario-comando") || !strings.Contains(string(payload), "canario-pasta") {
		t.Fatalf("aviso sem o comando: %s", payload)
	}
	var left notice
	msg := r.waitTopic(t, PhoneTopic(p))
	if strings.Contains(msg, "canario") || json.Unmarshal([]byte(msg), &left) != nil || !left.Partial || left.Project != "loja-api" {
		t.Fatalf("cópia no retransmissor: %s", msg)
	}
}
