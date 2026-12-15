package release

import (
	"context"
	"errors"
	"time"

	"github.com/americofreitasjr/envguard/internal/request"
)

type Grant struct {
	Method   string
	Issuer   string
	Subject  string
	Email    string
	AuthTime time.Time
	Nonce    string
}

func (g *Grant) AuditFields() map[string]any {
	authTime := ""
	if !g.AuthTime.IsZero() {
		authTime = g.AuthTime.Format(time.RFC3339)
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

func (e *DenyError) Error() string {
	return "pedido negado: " + e.Reason
}

func (e *DenyError) Unwrap() error {
	return ErrDenied
}
