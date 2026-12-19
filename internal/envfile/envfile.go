// Package envfile reads and writes plain .env files and per-value encrypted
// .env.enc files. Variable names stay readable; each value is an age message.
package envfile

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"regexp"
	"strings"

	"filippo.io/age"
)

const (
	Prefix           = "envguard:v1:"
	HeaderMagic      = "# envguard:v1"
	HeaderRecipients = "# envguard:recipients"
)

var (
	keyRegex       = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)
	safeValueRegex = regexp.MustCompile(`^[A-Za-z0-9_./:@+\-]*$`)
)

type Line struct {
	Raw       string // original text for comments and blank lines
	IsVar     bool
	Key       string
	Value     string // plaintext, or Prefix+ciphertext when Encrypted
	Encrypted bool
	Export    bool
}

type File struct {
	Recipients []string
	Lines      []Line
}

type KV struct {
	Key   string
	Value string
}

func splitLines(data []byte) []string {
	s := strings.TrimSuffix(string(data), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func findNonEmpty(lines []string, start int) int {
	for i := start; i < len(lines); i++ {
		if strings.TrimSpace(strings.TrimSuffix(lines[i], "\r")) != "" {
			return i
		}
	}
	return -1
}

// finalizeFile keeps only the last occurrence of each key.
func finalizeFile(lines []Line, recipients []string) *File {
	last := make(map[string]int)
	for i, l := range lines {
		if l.IsVar {
			last[l.Key] = i
		}
	}
	out := make([]Line, 0, len(lines))
	for i, l := range lines {
		if l.IsVar && last[l.Key] != i {
			continue
		}
		out = append(out, l)
	}
	return &File{Recipients: recipients, Lines: out}
}

func parseEnvLines(lines []string, start int, encryptedMode bool) ([]Line, error) {
	var out []Line
	for i := start; i < len(lines); i++ {
		raw := strings.TrimSuffix(lines[i], "\r")
		trimmed := strings.TrimSpace(raw)
		lineNo := i + 1

		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			out = append(out, Line{Raw: raw})
			continue
		}

		rest := trimmed
		export := false
		if strings.HasPrefix(rest, "export ") {
			export = true
			rest = strings.TrimSpace(strings.TrimPrefix(rest, "export "))
		}

		eq := strings.IndexByte(rest, '=')
		if eq < 0 {
			return nil, fmt.Errorf("linha %d: sintaxe inválida", lineNo)
		}
		key := strings.TrimSpace(rest[:eq])
		if !keyRegex.MatchString(key) {
			return nil, fmt.Errorf("linha %d: nome de variável inválido", lineNo)
		}

		valRaw := strings.TrimSpace(rest[eq+1:])
		value := ""
		encrypted := false

		switch {
		case encryptedMode && strings.HasPrefix(valRaw, Prefix):
			value = valRaw
			encrypted = true
		case strings.HasPrefix(valRaw, "'"):
			closeIdx := strings.IndexByte(valRaw[1:], '\'')
			if closeIdx < 0 {
				return nil, fmt.Errorf("linha %d: aspas simples sem fechamento", lineNo)
			}
			value = valRaw[1 : 1+closeIdx]
		case strings.HasPrefix(valRaw, "\""):
			var content strings.Builder
			current := valRaw[1:]
			j := i
			closed := false
			escaped := false
			for {
				for pos := 0; pos < len(current); pos++ {
					ch := current[pos]
					if escaped {
						content.WriteByte(ch)
						escaped = false
						continue
					}
					if ch == '\\' {
						content.WriteByte(ch)
						escaped = true
						continue
					}
					if ch == '"' {
						closed = true
						break
					}
					content.WriteByte(ch)
				}
				if closed {
					break
				}
				if j+1 >= len(lines) {
					return nil, fmt.Errorf("linha %d: aspas duplas sem fechamento", lineNo)
				}
				content.WriteByte('\n')
				j++
				current = strings.TrimSuffix(lines[j], "\r")
				escaped = false
			}
			value = decodeDoubleQuoted(content.String())
			i = j
		default:
			if idx := strings.Index(valRaw, " #"); idx >= 0 {
				valRaw = strings.TrimSpace(valRaw[:idx])
			}
			value = valRaw
		}

		out = append(out, Line{Raw: raw, IsVar: true, Key: key, Value: value, Encrypted: encrypted, Export: export})
	}
	return out, nil
}

func decodeDoubleQuoted(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			switch s[i+1] {
			case 'n':
				b.WriteByte('\n')
			case 'r':
				b.WriteByte('\r')
			case 't':
				b.WriteByte('\t')
			case '"':
				b.WriteByte('"')
			case '\\':
				b.WriteByte('\\')
			default:
				b.WriteByte(s[i])
				continue
			}
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// ValidKey says whether name is a variable name the .env files accept.
func ValidKey(name string) bool { return keyRegex.MatchString(name) }

func ParsePlain(data []byte) (*File, error) {
	lines, err := parseEnvLines(splitLines(data), 0, false)
	if err != nil {
		return nil, err
	}
	return finalizeFile(lines, nil), nil
}

func ParseEnc(data []byte) (*File, error) {
	lines := splitLines(data)
	h := findNonEmpty(lines, 0)
	if h < 0 || strings.TrimSpace(strings.TrimSuffix(lines[h], "\r")) != HeaderMagic {
		return nil, fmt.Errorf("cabeçalho %q ausente: não é um arquivo .env.enc do EnvGuard", HeaderMagic)
	}
	r := findNonEmpty(lines, h+1)
	if r < 0 {
		return nil, fmt.Errorf("linha %d: linha de recipients ausente", h+2)
	}
	rtrim := strings.TrimSpace(strings.TrimSuffix(lines[r], "\r"))
	if !strings.HasPrefix(rtrim, HeaderRecipients) {
		return nil, fmt.Errorf("linha %d: linha de recipients ausente", r+1)
	}
	recipients := strings.Fields(strings.TrimPrefix(rtrim, HeaderRecipients))
	if len(recipients) == 0 {
		return nil, fmt.Errorf("linha %d: ao menos um recipient é obrigatório", r+1)
	}
	parsed, err := parseEnvLines(lines, r+1, true)
	if err != nil {
		return nil, err
	}
	return finalizeFile(parsed, recipients), nil
}

func (f *File) MarshalEnc() []byte {
	var b strings.Builder
	b.WriteString(HeaderMagic + "\n")
	b.WriteString(HeaderRecipients)
	for _, r := range f.Recipients {
		b.WriteString(" " + r)
	}
	b.WriteByte('\n')
	for _, l := range f.Lines {
		if !l.IsVar {
			b.WriteString(l.Raw + "\n")
			continue
		}
		if l.Export {
			b.WriteString("export ")
		}
		b.WriteString(l.Key + "=")
		if l.Encrypted {
			b.WriteString(l.Value)
		} else {
			b.WriteString(quote(l.Value))
		}
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// FormatPlain writes KEY=value lines, quoting values that need it. Used only by
// the export the user asks for in the browser (doc 01 §10.8); never written to disk
// by the CLI.
func FormatPlain(kvs []KV) []byte {
	var b strings.Builder
	for _, kv := range kvs {
		b.WriteString(kv.Key)
		b.WriteByte('=')
		b.WriteString(quote(kv.Value))
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func quote(v string) string {
	if safeValueRegex.MatchString(v) {
		return v
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range v {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func (f *File) Vars() []Line {
	var out []Line
	for _, l := range f.Lines {
		if l.IsVar {
			out = append(out, l)
		}
	}
	return out
}

// PlainKeys returns the names of variables whose values are not encrypted.
func (f *File) PlainKeys() []string {
	var out []string
	for _, l := range f.Vars() {
		if !l.Encrypted {
			out = append(out, l.Key)
		}
	}
	return out
}

func (f *File) Set(key, value string, recips []age.Recipient) error {
	if !keyRegex.MatchString(key) {
		return fmt.Errorf("nome de variável inválido: %q", key)
	}
	enc, err := EncryptValue(value, recips)
	if err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	for i := range f.Lines {
		if f.Lines[i].IsVar && f.Lines[i].Key == key {
			f.Lines[i].Value = enc
			f.Lines[i].Encrypted = true
			return nil
		}
	}
	f.Lines = append(f.Lines, Line{IsVar: true, Key: key, Value: enc, Encrypted: true})
	return nil
}

func (f *File) Delete(key string) bool {
	found := false
	out := make([]Line, 0, len(f.Lines))
	for _, l := range f.Lines {
		if l.IsVar && l.Key == key {
			found = true
			continue
		}
		out = append(out, l)
	}
	f.Lines = out
	return found
}

func (f *File) EncryptAll(recips []age.Recipient) error {
	for i := range f.Lines {
		if f.Lines[i].IsVar && !f.Lines[i].Encrypted {
			enc, err := EncryptValue(f.Lines[i].Value, recips)
			if err != nil {
				return fmt.Errorf("%s: %w", f.Lines[i].Key, err)
			}
			f.Lines[i].Value = enc
			f.Lines[i].Encrypted = true
		}
	}
	return nil
}

// MergePlain encrypts the variables of p into f, replacing keys that already exist.
func (f *File) MergePlain(p *File, recips []age.Recipient) (added, replaced []string, err error) {
	for _, l := range p.Vars() {
		enc, err := EncryptValue(l.Value, recips)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", l.Key, err)
		}
		found := false
		for i := range f.Lines {
			if f.Lines[i].IsVar && f.Lines[i].Key == l.Key {
				f.Lines[i].Value = enc
				f.Lines[i].Encrypted = true
				found = true
				replaced = append(replaced, l.Key)
				break
			}
		}
		if !found {
			f.Lines = append(f.Lines, Line{IsVar: true, Key: l.Key, Value: enc, Encrypted: true, Export: l.Export})
			added = append(added, l.Key)
		}
	}
	return added, replaced, nil
}

func (f *File) DecryptAll(id age.Identity) ([]KV, error) {
	out := make([]KV, 0, len(f.Lines))
	for _, l := range f.Vars() {
		value := l.Value
		if l.Encrypted {
			plain, err := DecryptValue(l.Value, id)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", l.Key, err)
			}
			value = plain
		}
		out = append(out, KV{Key: l.Key, Value: value})
	}
	return out, nil
}

// Reencrypt decrypts every value with id and encrypts it again for recipStrs.
func (f *File) Reencrypt(id age.Identity, recipStrs []string) error {
	recips, err := ParseRecipients(recipStrs)
	if err != nil {
		return err
	}
	for i := range f.Lines {
		if !f.Lines[i].IsVar {
			continue
		}
		plain := f.Lines[i].Value
		if f.Lines[i].Encrypted {
			plain, err = DecryptValue(f.Lines[i].Value, id)
			if err != nil {
				return fmt.Errorf("%s: %w", f.Lines[i].Key, err)
			}
		}
		enc, err := EncryptValue(plain, recips)
		if err != nil {
			return fmt.Errorf("%s: %w", f.Lines[i].Key, err)
		}
		f.Lines[i].Value = enc
		f.Lines[i].Encrypted = true
	}
	f.Recipients = append([]string(nil), recipStrs...)
	return nil
}

func ParseRecipients(strs []string) ([]age.Recipient, error) {
	recips := make([]age.Recipient, 0, len(strs))
	for _, s := range strs {
		r, err := age.ParseX25519Recipient(s)
		if err != nil {
			return nil, fmt.Errorf("recipient inválido: %w", err)
		}
		recips = append(recips, r)
	}
	return recips, nil
}

func EncryptValue(v string, recips []age.Recipient) (string, error) {
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, recips...)
	if err != nil {
		return "", err
	}
	if _, err := io.WriteString(w, v); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	return Prefix + base64.RawStdEncoding.EncodeToString(buf.Bytes()), nil
}

func DecryptValue(s string, id age.Identity) (string, error) {
	if !strings.HasPrefix(s, Prefix) {
		return "", fmt.Errorf("valor não está cifrado")
	}
	raw, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(s, Prefix))
	if err != nil {
		return "", fmt.Errorf("valor cifrado corrompido")
	}
	r, err := age.Decrypt(bytes.NewReader(raw), id)
	if err != nil {
		return "", err
	}
	out, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	return string(out), nil
}
