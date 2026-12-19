package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/vault"
)

// vaultSender sends the vault to its remote in the background while the home
// is open (doc 06 §25.2): the page writes and commits locally and answers at
// once; the sending comes right after, one at a time, and several writes in a
// row become one sending. A registry conflict found on the way discards this
// side's change (decision 45) and leaves an alert for the next page.
//
// Outside the home (run, edit, init in a terminal) a.send is nil and the
// commands send at the end, as before.
type vaultSender struct {
	a     *App
	delay time.Duration // gathers writes made in a row

	git sync.Mutex // one git operation at a time: the page or the sending

	mu      sync.Mutex
	idle    *sync.Cond
	pending bool
	running bool
	alert   string
}

func newVaultSender(a *App) *vaultSender {
	s := &vaultSender{a: a, delay: 300 * time.Millisecond}
	s.idle = sync.NewCond(&s.mu)
	return s
}

// lockVault holds the vault's git while the page writes, so the sending never
// runs in the middle; outside the home it does nothing.
func (a *App) lockVault() func() {
	if a.send == nil {
		return func() {}
	}
	a.send.git.Lock()
	return a.send.git.Unlock
}

// kick asks for a sending; it returns at once.
func (s *vaultSender) kick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = true
	if s.running {
		return
	}
	s.running = true
	go s.loop()
}

func (s *vaultSender) loop() {
	for {
		time.Sleep(s.delay)
		s.mu.Lock()
		s.pending = false
		s.mu.Unlock()

		alert := s.sendOnce()

		s.mu.Lock()
		if alert != "" {
			s.alert = alert
		}
		if !s.pending {
			s.running = false
			s.idle.Broadcast()
			s.mu.Unlock()
			return
		}
		s.mu.Unlock()
	}
}

// sendOnce syncs with the remote and returns the alert for the page, if any.
func (s *vaultSender) sendOnce() string {
	a := s.a
	dev := a.loadDeviceQuiet()
	repo := a.vaultRepo(dev)
	if repo.Remote == "" || !repo.Exists() {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*vault.GitTimeout)
	defer cancel()
	s.git.Lock()
	res, err := repo.Sync(ctx)
	s.git.Unlock()
	a.regInvalidate()
	var ce *vault.ConflictError
	switch {
	case res.RegistryDropped:
		return capitalize(ErrRegistryConflict.Error()) + "."
	case errors.As(err, &ce):
		return "O envio ao repositório do cofre parou num conflito. Abra o Cofre para ver as variáveis e escolher o lado."
	case err != nil:
		// Network or remote down: the commit stays here and the Cofre shows
		// it as pending; it goes in the next sending.
		fmt.Fprintf(a.stderr(), "aviso: o cofre não foi enviado ao repositório (%v); vai no próximo envio\n", plainGitError(err))
	}
	return ""
}

// takeAlert returns the alert of the last sending, once.
func (s *vaultSender) takeAlert() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	msg := s.alert
	s.alert = ""
	return msg
}

// wait blocks until no sending is pending or running, up to limit.
func (s *vaultSender) wait(limit time.Duration) bool {
	done := make(chan struct{})
	go func() {
		s.mu.Lock()
		for s.running {
			s.idle.Wait()
		}
		s.mu.Unlock()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(limit):
		return false
	}
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}
