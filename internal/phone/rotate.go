package phone

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/keystore"
)

// CodeLife is how long a pairing code lasts in the relay.
const CodeLife = 5 * time.Minute

// A code read in its last second is still answered: the person takes a while
// on the phone (Face ID, permission of the notices). Tests shorten both.
var (
	codeWait   = CodeLife
	answerWait = 5 * time.Minute
)

// Pair runs a pairing whose code does not expire while the screen waits
// (doc 06 §40.3, T241): a new code is made renew before the current one
// ends, and show is called with each new pairing (to redraw the QR). A code
// already read and not yet answered keeps being waited for answerWait past
// its own 5 minutes. The first phone that checks is saved, once; Pair ends
// when ctx ends.
func Pair(ctx context.Context, relay Relay, computer string, userID []byte, known []keystore.Phone, now func() time.Time,
	poll, renew time.Duration, show func(*Pairing), save func(*Paired) error) (keystore.Phone, error) {
	if now == nil {
		now = time.Now
	}
	if renew <= 0 || renew >= CodeLife {
		renew = CodeLife - 45*time.Second
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type result struct {
		ph  keystore.Phone
		err error
	}
	found := make(chan result, 1)
	var once sync.Once
	saveOnce := func(pd *Paired) error {
		err := errAlready
		once.Do(func() { err = save(pd) })
		return err
	}
	start := func() error {
		p, err := StartPairing(ctx, relay, computer, userID, known, now)
		if err != nil {
			return err
		}
		if show != nil {
			show(p)
		}
		go func() {
			wctx, wcancel := context.WithTimeout(ctx, codeWait+answerWait)
			defer wcancel()
			ph, err := p.Wait(wctx, poll, saveOnce)
			if err == errAlready || (err != nil && wctx.Err() != nil) {
				return // another code won, or this one ended
			}
			select {
			case found <- result{ph, err}:
			default:
			}
		}()
		return nil
	}
	if err := start(); err != nil {
		return keystore.Phone{}, err
	}
	t := time.NewTicker(renew)
	defer t.Stop()
	for {
		select {
		case r := <-found:
			return r.ph, r.err
		case <-ctx.Done():
			return keystore.Phone{}, ctx.Err()
		case <-t.C:
			_ = start() // the relay failing now: the current code still works until it ends
		}
	}
}

type alreadyErr struct{}

func (alreadyErr) Error() string { return "celular já pareado" }

var errAlready error = alreadyErr{}

// Expires is when the code of p ends in the relay.
func (p *Pairing) Expires() time.Time { return time.Unix(p.offer.Expires, 0) }

// PhoneTopic is the topic where this computer also leaves the requests for
// a phone (doc 06 §40.3, R43): the app finds them when it opens, even if the
// notice did not arrive. It comes from the ID of the passkey of that phone,
// which only this computer and the phone know; the app computes the same.
func PhoneTopic(p keystore.Phone) string {
	h := sha256.Sum256(p.Passkey.ID)
	return "c-" + hex.EncodeToString(h[:16])
}
