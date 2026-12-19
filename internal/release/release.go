package release

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/request"
)

type Grant struct {
	Method   string
	Issuer   string
	Subject  string
	Email    string
	AuthTime time.Time
	Nonce    string
	// TOTPStep is the authenticator time step used (MethodTOTP only); the next
	// approval must use a later one.
	TOTPStep int64
	// PasskeyKind and PasskeyName say which passkey approved (MethodPasskey
	// only). Never its ID or the signature (doc 06 §21.6).
	PasskeyKind string
	PasskeyName string
}

func (g *Grant) AuditFields() map[string]any {
	authTime := ""
	if !g.AuthTime.IsZero() {
		authTime = g.AuthTime.Format(time.RFC3339)
	}
	if g.Method == MethodConfirm {
		return map[string]any{"method": g.Method, "auth_time": authTime, "nonce": g.Nonce}
	}
	if g.Method == keystore.MethodPasskey {
		return map[string]any{"method": g.Method, "passkey_kind": g.PasskeyKind, "passkey_name": g.PasskeyName, "auth_time": authTime, "nonce": g.Nonce}
	}
	if g.Method == "totp" {
		return map[string]any{"method": g.Method, "totp_step": g.TOTPStep, "nonce": g.Nonce}
	}
	return map[string]any{
		"method":    g.Method,
		"issuer":    g.Issuer,
		"subject":   g.Subject,
		"email":     g.Email,
		"auth_time": authTime,
		"nonce":     g.Nonce,
	}
}

type Releaser interface {
	Release(ctx context.Context, req *request.Request) (*Grant, error)
}

var (
	ErrDenied  = errors.New("pedido negado")
	ErrExpired = errors.New("pedido expirou sem resposta")
)

type DenyError struct {
	Reason string
}

// ReasonUser is the reason of a request denied by the click on Negar. The CLI
// can compare with it to print only "erro: pedido negado." (no reason to add).
const ReasonUser = "negado pelo usuário"

func (e *DenyError) Error() string {
	return "pedido negado: " + e.Reason
}

// denyText is the reason for the result page, without repeating its title
// ("Pedido negado"): the click on Negar needs no reason; the others say why
// ("Código do app autenticador incorreto (3 tentativas).").
func denyText(e *DenyError) string {
	r := strings.TrimSpace(e.Reason)
	if r == "" || r == ReasonUser {
		return "Nada foi liberado."
	}
	rs := []rune(r)
	return strings.ToUpper(string(rs[0])) + string(rs[1:]) + ". Nada foi liberado."
}

func (e *DenyError) Unwrap() error {
	return ErrDenied
}
