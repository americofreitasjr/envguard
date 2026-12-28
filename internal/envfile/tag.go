package envfile

import (
	"fmt"
	"regexp"
	"strings"
)

// HeaderTag starts the comment line that names a file's environment (doc 06
// §15.1). It is not a secret and proves nothing: the approval page shows the
// file and tag actually used (R28).
const HeaderTag = "# envguard:tag"

// MaxTag is the longest tag accepted.
const MaxTag = 32

var tagRegex = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// NormalizeTag lowercases s and checks it: 1 to 32 characters among a-z, 0-9,
// "-" and "_". An empty s is no tag.
func NormalizeTag(s string) (string, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	if t == "" {
		return "", nil
	}
	if len(t) > MaxTag {
		return "", fmt.Errorf("o ambiente %q tem mais de %d caracteres", s, MaxTag)
	}
	if !tagRegex.MatchString(t) {
		return "", fmt.Errorf("o ambiente %q só pode ter letras sem acento, números, - e _ (sem espaço)", s)
	}
	return t, nil
}

// IsTag reports whether s is a valid, already normalized tag.
func IsTag(s string) bool { return tagRegex.MatchString(s) }

var tagWords = map[string]string{
	"dev": "dev", "develop": "dev", "development": "dev", "desenv": "dev",
	"hml": "hml", "homolog": "hml", "homologacao": "hml", "stg": "hml", "stage": "hml", "staging": "hml",
	"prd": "prd", "prod": "prd", "production": "prd", "producao": "prd",
	"qa": "test", "test": "test", "teste": "test", "testing": "test",
	"local": "local",
}

// SuggestTag guesses the tag from a file name (doc 06 §15.1): dev.env → dev,
// .env.production → prd. No known word means no tag.
func SuggestTag(name string) string {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return r == '.' || r == '-' || r == '_' || r == ' '
	})
	for _, w := range words {
		if t, ok := tagWords[w]; ok {
			return t
		}
	}
	return ""
}

func tagOf(raw string) (string, bool) {
	s := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
	if !strings.HasPrefix(s, HeaderTag) {
		return "", false
	}
	rest := strings.TrimPrefix(s, HeaderTag)
	if rest != "" && rest[0] != ' ' && rest[0] != '\t' {
		return "", false
	}
	return strings.TrimSpace(rest), true
}

// Tag returns the file's tag, or "" when it has none.
func (f *File) Tag() string {
	for _, l := range f.Lines {
		if l.IsVar {
			continue
		}
		if t, ok := tagOf(l.Raw); ok {
			return t
		}
	}
	return ""
}

// SetTag replaces the file's tag line; "" removes it. The tag must already be
// normalized.
func (f *File) SetTag(tag string) {
	out := make([]Line, 0, len(f.Lines)+1)
	if tag != "" {
		out = append(out, Line{Raw: HeaderTag + " " + tag})
	}
	for _, l := range f.Lines {
		if !l.IsVar {
			if _, ok := tagOf(l.Raw); ok {
				continue
			}
		}
		out = append(out, l)
	}
	f.Lines = out
}

// IsEnc reports whether data starts with the EnvGuard header (doc 06 §15.5).
func IsEnc(data []byte) bool {
	s := strings.TrimLeft(string(data), " \t\r\n")
	line, _, _ := strings.Cut(s, "\n")
	return strings.TrimSpace(line) == HeaderMagic
}

// Templates are the model files of a project (.env.example and the like):
// they hold example values, never secrets, and are never protected nor
// counted as a plain .env (doc 06 §31.7).
var Templates = []string{".env.example", ".env.sample", ".env.template", ".env.dist"}

// IsTemplate says whether name is one of Templates.
func IsTemplate(name string) bool {
	for _, t := range Templates {
		if name == t {
			return true
		}
	}
	return false
}

// IsPlainName says whether name is a plain .env left in a project folder:
// .env or .env.<algo>, not encrypted (.enc) and not a model (doc 06 §31.7).
func IsPlainName(name string) bool {
	if name != ".env" && !strings.HasPrefix(name, ".env.") {
		return false
	}
	return !strings.HasSuffix(name, ".enc") && !IsTemplate(name)
}
