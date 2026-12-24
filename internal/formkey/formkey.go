// Package formkey reads a form that carries a recovery key (doc 06 §33.6 and
// §45): the key is kept as bytes, that the caller wipes, never as a string.
package formkey

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// maxForm bounds the body of a form with a key.
const maxForm = 64 << 10

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

// Read parses an urlencoded body like ParseForm, but the field
// secret is decoded into bytes and left out of r.PostForm and r.Form. The
// body read is wiped.
func Read(r *http.Request, secret string) ([]byte, error) {
	if ct := r.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
		return nil, errors.New("formulário inválido")
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxForm+1))
	defer wipe(body)
	if err != nil || len(body) > maxForm {
		return nil, errors.New("formulário grande demais")
	}
	vals := url.Values{}
	var sec []byte
	for _, pair := range bytes.Split(body, []byte("&")) {
		if len(pair) == 0 {
			continue
		}
		k, v, _ := bytes.Cut(pair, []byte("="))
		key, err := url.QueryUnescape(string(k))
		if err != nil {
			wipe(sec)
			return nil, errors.New("formulário inválido")
		}
		if key == secret {
			wipe(sec)
			if sec, err = unescapeBytes(v); err != nil {
				return nil, errors.New("formulário inválido")
			}
			continue
		}
		val, err := url.QueryUnescape(string(v))
		if err != nil {
			wipe(sec)
			return nil, errors.New("formulário inválido")
		}
		vals.Add(key, val)
	}
	r.PostForm, r.Form = vals, vals
	return sec, nil
}

// unescapeBytes decodes a value of an urlencoded body ("+" is a space).
func unescapeBytes(v []byte) ([]byte, error) {
	out := make([]byte, 0, len(v))
	for i := 0; i < len(v); i++ {
		switch c := v[i]; c {
		case '+':
			out = append(out, ' ')
		case '%':
			if i+2 >= len(v) || unhex(v[i+1]) < 0 || unhex(v[i+2]) < 0 {
				wipe(out)
				return nil, errors.New("escape inválido")
			}
			out = append(out, byte(unhex(v[i+1])<<4|unhex(v[i+2])))
			i += 2
		default:
			out = append(out, c)
		}
	}
	return out, nil
}

func unhex(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}
