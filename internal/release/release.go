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
	if g.Method == MethodConfirm || g.Method == MethodRecovery {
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

// ReasonPhone: "Não fui eu" on the phone (doc 06 §39.5).
const ReasonPhone = "negado no celular"

func (e *DenyError) Error() string {
	return "pedido negado: " + e.Reason
}

// denyText is the reason for the result page, without repeating its title
// ("Pedido negado"): the click on Negar needs no reason; the others say why
// ("Código do app autenticador incorreto (3 tentativas)."). It ends with what
// did not happen, by the request's operation (doc 06 §29.4).
func denyText(e *DenyError, op string) string {
	nothing := NothingText(op)
	r := strings.TrimSpace(e.Reason)
	if r == "" || r == ReasonUser {
		return nothing
	}
	rs := []rune(r)
	return strings.ToUpper(string(rs[0])) + string(rs[1:]) + ". " + nothing
}

// NothingText says what did not happen when a request of the operation op is
// denied or expires (doc 06 §29.4): "Nada foi liberado." for what releases
// values (run, edit, export), and the operation's own words for the others.
func NothingText(op string) string {
	switch op {
	case "delete", "ssh-delete", "safe-delete":
		return "Nada foi excluído."
	case "ssh-file-delete":
		return "Nada foi apagado."
	case "ssh", "ssh-test", "ssh-read":
		return "Nenhuma conexão foi aberta."
	case "ssh-install", "ssh-remove-old", "ssh-host":
		return "Nada mudou."
	case "uninstall":
		return "Nada foi removido; o EnvGuard continua instalado."
	case "safe-replace", "config", "projects", "recipients-add", "recipients-remove", "recovery-new", "recovery-close", "recipients-complete", "access-check",
		"recipients-recover", "vault-remove", "passkey-add", "passkey-remove", "phone-add", "phone-remove", "phone-lost", "wsl":
		return "Nada mudou."
	}
	return "Nada foi liberado."
}

func (e *DenyError) Unwrap() error {
	return ErrDenied
}
