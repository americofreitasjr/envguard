package vault

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

func jsonMarshal(v any) ([]byte, error) { return json.MarshalIndent(v, "", "  ") }

func jsonUnmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

var urlCreds = regexp.MustCompile(`://[^/@\s]+@`)

// redact hides credentials embedded in a URL (https://user:token@host).
func redact(s string) string { return urlCreds.ReplaceAllString(s, "://***@") }

type side struct {
	val string
	enc bool
	ok  bool
}

func varsOf(f *envfile.File) map[string]side {
	m := map[string]side{}
	if f == nil {
		return m
	}
	for _, l := range f.Vars() {
		m[l.Key] = side{l.Value, l.Encrypted, true}
	}
	return m
}

// MergeEnc joins two versions of a .env.enc changed from a common base, by
// variable: a variable changed on one side only takes that side; changed on both
// sides to different values is a conflict. Values stay encrypted: comparison is
// on the stored ciphertext, never decrypted. A change of recipients on either
// side, with both sides changed, is a conflict on the whole file: values
// encrypted for different key lists must not be mixed.
// base is nil when the file did not exist at the base.
func MergeEnc(base, ours, theirs []byte) ([]byte, *Conflict) {
	return MergeEncPrefer(base, ours, theirs, "")
}

// Sides a conflict can be resolved to.
const (
	PreferOurs   = "ours"
	PreferTheirs = "theirs"
)

// MergeEncPrefer is MergeEnc where conflicts take the preferred side ("ours" or
// "theirs"); "" keeps them as conflicts. The choice is made on ciphertext, so
// resolving never decrypts anything. A whole-file conflict (recipients, or a
// file removed on one side) takes the preferred side's file; nil means removed.
func MergeEncPrefer(base, ours, theirs []byte, prefer string) ([]byte, *Conflict) {
	pick := func() ([]byte, *Conflict) {
		if prefer == PreferOurs {
			return ours, nil
		}
		return theirs, nil
	}
	if ours == nil || theirs == nil {
		if prefer != "" {
			return pick()
		}
		return nil, &Conflict{Why: "removido de um lado e alterado do outro"}
	}
	o, err1 := envfile.ParseEnc(ours)
	t, err2 := envfile.ParseEnc(theirs)
	if err1 != nil || err2 != nil {
		return nil, &Conflict{Why: "arquivo inválido"}
	}
	var b *envfile.File
	if base != nil {
		if b, err1 = envfile.ParseEnc(base); err1 != nil {
			return nil, &Conflict{Why: "arquivo inválido"}
		}
	}
	bv, ov, tv := varsOf(b), varsOf(o), varsOf(t)

	if !slices.Equal(o.Recipients, t.Recipients) {
		var names []string
		seen := map[string]bool{}
		for _, m := range []map[string]side{ov, tv} {
			for k, s := range m {
				if bv[k] != s && !seen[k] {
					seen[k] = true
					names = append(names, k)
				}
			}
		}
		if prefer != "" {
			return pick()
		}
		slices.Sort(names)
		return nil, &Conflict{Vars: names, Why: "chaves (recipients) diferentes"}
	}

	var conflicts []string
	take := map[string]side{} // keys whose result is the remote's
	keys := map[string]bool{}
	for _, m := range []map[string]side{bv, ov, tv} {
		for k := range m {
			keys[k] = true
		}
	}
	for k := range keys {
		bs, os_, ts := bv[k], ov[k], tv[k]
		switch {
		case os_ == ts:
		case os_ == bs:
			take[k] = ts
		case ts == bs:
		case prefer == PreferTheirs:
			take[k] = ts
		case prefer == PreferOurs:
		default:
			conflicts = append(conflicts, k)
		}
	}
	if len(conflicts) > 0 {
		slices.Sort(conflicts)
		return nil, &Conflict{Vars: conflicts}
	}

	out := &envfile.File{Recipients: o.Recipients}
	for _, l := range o.Lines {
		if l.IsVar {
			if s, ok := take[l.Key]; ok {
				if !s.ok {
					continue
				}
				l.Value = s.val
				l.Encrypted = s.enc
				delete(take, l.Key)
			}
		}
		out.Lines = append(out.Lines, l)
	}
	// Variables added on the remote, in the remote's order.
	for _, l := range t.Lines {
		if s, ok := take[l.Key]; ok && l.IsVar && s.ok {
			out.Lines = append(out.Lines, l)
			delete(take, l.Key)
		}
	}
	merged := out.MarshalEnc()
	if bytes.Equal(merged, ours) {
		return ours, nil
	}
	return merged, nil
}
