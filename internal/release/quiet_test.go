package release

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
)

// T257 (doc 06 §43): a command of the terminal approved on the phone opens
// nothing on the computer; without an answer, or without a notice, the page
// opens once; what the phone cannot show opens the page at once.
func TestT257PhoneAlone(t *testing.T) {
	grant := &Grant{Method: keystore.MethodPasskey, PasskeyKind: keystore.PasskeyPhoneApp, PasskeyName: "iPhone da Ana"}
	ask := func(quiet time.Duration, req *request.Request, phone PhoneAsker) (opened int32, out string, took time.Duration, err error) {
		var n atomic.Int32
		var b strings.Builder
		start := time.Now()
		var first atomic.Int64
		o := &Passkey{Config: keystore.Config{Phones: []keystore.Phone{{Name: "iPhone da Ana"}}, TimeoutSec: 2}, UserID: pkUser, Out: &b, Quiet: quiet, Phone: phone,
			OpenBrowser: func(u string) error {
				n.Add(1)
				first.CompareAndSwap(0, int64(time.Since(start)))
				go func() { // the page, as its script does
					for i := 0; i < 400; i++ {
						resp, err := http.Get(u + "/estado")
						if err != nil {
							return
						}
						resp.Body.Close()
						time.Sleep(10 * time.Millisecond)
					}
				}()
				return nil
			}}
		_, err = o.Release(context.Background(), req)
		return n.Load(), b.String(), time.Duration(first.Load()), err
	}
	run := func() *request.Request {
		return &request.Request{ID: "cel", Op: "run", File: "/tmp/x.env.enc", FileSHA256: "00", Project: "loja-api", Argv: []string{"npm", "start"}}
	}
	after := func(d time.Duration) PhoneAsker {
		return func(ctx context.Context, _ *request.Request, _ time.Time) (*Grant, error) {
			select {
			case <-time.After(d):
				return grant, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
	}
	began := time.Now()
	n, out, _, err := ask(time.Second, run(), after(30*time.Millisecond))
	if err != nil || n != 0 || time.Since(began) > 900*time.Millisecond || !strings.Contains(out, "aprove no celular (iPhone da Ana)") || !strings.Contains(out, "http://localhost:") {
		t.Fatalf("caminho feliz: abriu %d vezes, %v, %q", n, err, out)
	}
	if n, out, _, err = ask(100*time.Millisecond, run(), after(400*time.Millisecond)); err != nil || n != 1 || !strings.Contains(out, "sem resposta do celular") {
		t.Fatalf("sem resposta: abriu %d vezes, %v, %q", n, err, out)
	}
	// The notice did not go: the page at once, and the copy in the relay may
	// still be answered.
	noNotice := func(ctx context.Context, r *request.Request, e time.Time) (*Grant, error) {
		ctx.Value(noNoticeKey{}).(func())()
		return after(300*time.Millisecond)(ctx, r, e)
	}
	n, out, took, err := ask(time.Minute, run(), noNotice)
	if err != nil || n != 1 || took > 250*time.Millisecond || !strings.Contains(out, "o aviso não chegou ao celular") {
		t.Fatalf("aviso não enviado: abriu %d vezes em %v, %v, %q", n, took, err, out)
	}
	failed := func(context.Context, *request.Request, time.Time) (*Grant, error) { return nil, errors.New("sem rede") }
	if n, _, _, err = ask(time.Minute, run(), failed); err == nil || n != 1 {
		t.Fatalf("celular fora do ar: abriu %d vezes, %v", n, err)
	}
	warned := run()
	warned.SystemVars = []string{"PATH"}
	cfg, _ := request.NewNoFile("config", []string{"reauth", "15m"})
	for name, r := range map[string]*request.Request{"com aviso na página": warned, "configuração": cfg} {
		if n, _, took, err := ask(time.Minute, r, after(200*time.Millisecond)); err != nil || n != 1 || took > 150*time.Millisecond {
			t.Errorf("%s: a página deveria abrir na hora: %d em %v, %v", name, n, took, err)
		}
	}
	if c, partial := phoneCommand(warned); c != "npm start" || !partial {
		t.Errorf("o celular precisa mandar conferir no computador: %q %v", c, partial)
	}
}
