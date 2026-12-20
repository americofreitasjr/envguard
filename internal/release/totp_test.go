package release

import (
	"bytes"
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/totp"
)

const testTOTPSecret = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"

var totpNow = time.Unix(1_800_000_015, 0)

func releaseTOTP(t *testing.T, lastStep int64, action func(t *testing.T, pageURL string)) (*Grant, error, *bytes.Buffer) {
	t.Helper()
	req := &request.Request{ID: "t", Op: "run", File: "/tmp/x.env.enc", FileSHA256: "00", Argv: []string{"npm", "run", "dev"}}
	return releaseTOTPWith(t, lastStep, req, action)
}

// releaseTOTPReq is releaseTOTP for another request, with no code used yet.
func releaseTOTPReq(t *testing.T, req *request.Request, action func(t *testing.T, pageURL string)) (*Grant, error, *bytes.Buffer) {
	t.Helper()
	return releaseTOTPWith(t, 0, req, action)
}

func releaseTOTPWith(t *testing.T, lastStep int64, req *request.Request, action func(t *testing.T, pageURL string)) (*Grant, error, *bytes.Buffer) {
	t.Helper()
	out := &bytes.Buffer{}
	var wg sync.WaitGroup
	o := &TOTP{
		Config: keystore.Config{Method: keystore.MethodTOTP, TOTPSecret: testTOTPSecret, TimeoutSec: 5},
		OpenBrowser: func(u string) error {
			wg.Add(1)
			go func() { defer wg.Done(); action(t, u) }()
			return nil
		},
		Out:      out,
		Now:      func() time.Time { return totpNow },
		LastStep: func() int64 { return lastStep },
	}
	g, err := o.Release(context.Background(), req)
	wg.Wait()
	return g, err, out
}

func postCode(t *testing.T, client *http.Client, pageURL, csrf, code string) string {
	t.Helper()
	return bodyString(t, mustPostForm(t, client, pageURL+"/approve", url.Values{"csrf": {csrf}, "code": {code}}, http.StatusOK))
}

func TestTOTPApprove(t *testing.T) {
	code, _ := totp.Code(testTOTPSecret, totpNow)
	g, err, out := releaseTOTP(t, 0, func(t *testing.T, u string) {
		c := noRedirectClient()
		page := bodyString(t, mustGet(t, c, u, http.StatusOK))
		if !strings.Contains(page, `name="code"`) || strings.Contains(page, "Autorizar com Google") {
			t.Error("página sem campo de código")
		}
		if body := postCode(t, c, u, extractCSRF(t, page), code[:3]+" "+code[3:]); !strings.Contains(body, "Autorizado") {
			t.Errorf("código válido não autorizou: %s", body)
		}
	})
	if err != nil || g == nil || g.Method != keystore.MethodTOTP || g.TOTPStep != totp.Step(totpNow) {
		t.Fatalf("grant=%+v err=%v", g, err)
	}
	if strings.Contains(out.String(), code) || strings.Contains(out.String(), testTOTPSecret) {
		t.Fatal("código ou chave impressos no terminal")
	}
	if f := g.AuditFields(); f["totp_step"] != g.TOTPStep || f["email"] != nil {
		t.Fatalf("campos de auditoria inesperados: %v", f)
	}
}

func TestTOTPWrongCodesDeny(t *testing.T) {
	_, err, _ := releaseTOTP(t, 0, func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		if b := postCode(t, c, u, csrf, "000000"); !strings.Contains(b, "2 tentativas restantes") {
			t.Errorf("esperava 2 tentativas restantes: %s", b)
		}
		if b := postCode(t, c, u, csrf, "abc"); !strings.Contains(b, "1 tentativa restante") {
			t.Error("esperava 1 tentativa restante")
		}
		if b := postCode(t, c, u, csrf, "111111"); !strings.Contains(b, "Pedido negado") {
			t.Error("terceira tentativa não negou")
		}
	})
	assertDenied(t, err)
}

// T160 (doc 06 §29.6, doc 01 §10.6): the code of the step already used says
// so, with the seconds until the next code, spends no attempt and never
// approves, however many times it is sent; the next code approves.
func TestTOTPReplayRejected(t *testing.T) {
	step := totp.Step(totpNow)
	code, _ := totp.Code(testTOTPSecret, totpNow)
	next, _ := totp.Code(testTOTPSecret, totpNow.Add(totp.Period*time.Second))
	g, err, _ := releaseTOTP(t, step, func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		for i := 0; i < 2*MaxCodeAttempts; i++ {
			b := postCode(t, c, u, csrf, code)
			if !strings.Contains(b, "Este código já foi usado. Aguarde o próximo código (15 s).") || !strings.Contains(b, "3 tentativas restantes") || strings.Contains(b, "Autorizado") {
				t.Fatalf("código já usado, vez %d: %s", i+1, b)
			}
		}
		d := postFetch(t, c, u+"/approve", url.Values{"csrf": {csrf}, "code": {code}})
		if d.Result != "tentar" || d.Wait != 15 || d.AttemptsLeft != MaxCodeAttempts {
			t.Errorf("resposta ao script: %+v", d)
		}
		if b := postCode(t, c, u, csrf, next); !strings.Contains(b, "Autorizado") {
			t.Errorf("o código seguinte não aprovou: %s", b)
		}
	})
	if err != nil || g == nil || g.TOTPStep != step+1 {
		t.Fatalf("grant=%+v err=%v", g, err)
	}
}

// T160: a code of a step before the last used counts as a wrong code and asks
// for the current one; three of them deny.
func TestTOTPOlderStepIsWrong(t *testing.T) {
	old, _ := totp.Code(testTOTPSecret, totpNow.Add(-totp.Period*time.Second))
	_, err, _ := releaseTOTP(t, totp.Step(totpNow), func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		if b := postCode(t, c, u, csrf, old); !strings.Contains(b, "Digite o código que aparece agora no app.") || !strings.Contains(b, "2 tentativas restantes") {
			t.Errorf("passo anterior: %s", b)
		}
		postCode(t, c, u, csrf, old)
		if b := postCode(t, c, u, csrf, old); !strings.Contains(b, "Pedido negado") {
			t.Errorf("três códigos antigos não negaram: %s", b)
		}
	})
	assertDenied(t, err)
}

// T160: once the next code is already there, the used one asks for it.
func TestUsedCodeWait(t *testing.T) {
	step := totp.Step(totpNow)
	if r := usedCode(step, totpNow); !r.free || r.wait != 15 {
		t.Errorf("espera: %+v", r)
	}
	if r := usedCode(step-1, totpNow); !r.free || r.wait != 0 || r.msg != "Este código já foi usado. Digite o código que aparece agora no app." {
		t.Errorf("próximo já disponível: %+v", r)
	}
}

func TestTOTPWrongCSRFAndDeny(t *testing.T) {
	code, _ := totp.Code(testTOTPSecret, totpNow)
	_, err, _ := releaseTOTP(t, 0, func(t *testing.T, u string) {
		c := noRedirectClient()
		csrf := extractCSRF(t, bodyString(t, mustGet(t, c, u, http.StatusOK)))
		drain(mustPostForm(t, c, u+"/approve", url.Values{"csrf": {strings.Repeat("0", 64)}, "code": {code}}, http.StatusForbidden))
		drain(mustPostForm(t, c, u+"/deny", url.Values{"csrf": {csrf}}, http.StatusOK))
	})
	assertDenied(t, err)
}
