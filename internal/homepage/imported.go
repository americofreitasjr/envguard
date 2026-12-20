package homepage

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"

	"filippo.io/age"
)

// O envio aceita o arquivo exportado (doc 06 §33.4, R36, decisão 73): an
// export of the EnvGuard (age with a passphrase, one .env or a zip of them)
// is recognized by the age header, never by its name, and opened with the
// passphrase only in memory. Each .env inside then follows the upload as if
// it had been sent by itself (encrypted at once, the bytes wiped). A forged
// file is bounded: the scrypt work factor at most what the EnvGuard uses,
// at most 20 entries of 256 KB, each read with a limit.

// maxExportWorkFactor is the scrypt work factor of age's default, the one
// the export uses; a variable only for tests.
var maxExportWorkFactor = 18

const (
	// maxExportAge bounds an exported file: 20 × 256 KB plus the header and
	// the zip's own bytes.
	maxExportAge = maxUploadFiles*maxUploadSize + 64<<10
	// maxPassphrase bounds the passphrase field.
	maxPassphrase = 1 << 10
)

var (
	ageMagic = []byte("age-encryption.org/v1\n")
	zipMagic = []byte("PK\x03\x04")
)

// errExportOpen never says which part failed, nor shows any value.
var errExportOpen = errors.New("Senha errada, ou o arquivo não é uma exportação do EnvGuard.")

var errPlainZip = errors.New("Este é um zip em texto puro; descompacte e envie os arquivos.")

func isAgeFile(data []byte) bool { return bytes.HasPrefix(data, ageMagic) }
func isZipFile(data []byte) bool { return bytes.HasPrefix(data, zipMagic) }

// exportedFile is one .env taken out of an export, in memory.
type exportedFile struct {
	name    string // the last component of its name
	project string // the first folder in the zip, a suggestion for Conferir
	data    []byte
}

// openExport decrypts an exported file with pass and returns its .env files.
// sent is the name the browser gave, used for one file without a zip
// ("loja-api.env.prd.age" -> project "loja-api", name ".env.prd"). On error
// nothing is kept.
func openExport(data, pass []byte, sent string, room int) ([]exportedFile, error) {
	if len(pass) == 0 {
		return nil, errors.New("Este arquivo foi exportado com senha: escreva a senha no campo acima e envie de novo.")
	}
	id, err := age.NewScryptIdentity(string(pass))
	if err != nil {
		return nil, errExportOpen
	}
	id.SetMaxWorkFactor(maxExportWorkFactor)
	r, err := age.Decrypt(bytes.NewReader(data), id)
	if err != nil {
		return nil, errExportOpen
	}
	plain, err := io.ReadAll(io.LimitReader(r, maxExportAge+1))
	defer wipe(plain)
	if err != nil {
		return nil, errExportOpen
	}
	if len(plain) > maxExportAge {
		return nil, fmt.Errorf("a exportação passa do limite de %d arquivos de até %d KB", maxUploadFiles, maxUploadSize>>10)
	}
	if !isZipFile(plain) {
		if len(plain) > maxUploadSize {
			return nil, fmt.Errorf("o arquivo exportado tem mais de %d KB; um .env costuma ter poucos KB", maxUploadSize>>10)
		}
		project, name := splitExportName(sent)
		return []exportedFile{{name: name, project: project, data: bytes.Clone(plain)}}, nil
	}
	zr, err := zip.NewReader(bytes.NewReader(plain), int64(len(plain)))
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, errExportOpen
	}
	if len(zr.File) > maxUploadFiles {
		return nil, fmt.Errorf("a exportação tem mais de %d arquivos; envie no máximo %d por vez", maxUploadFiles, maxUploadFiles)
	}
	var out []exportedFile
	drop := func() {
		for _, f := range out {
			wipe(f.data)
		}
	}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := path.Base(strings.ReplaceAll(f.Name, `\`, "/"))
		if f.UncompressedSize64 > maxUploadSize {
			drop()
			return nil, fmt.Errorf("%s, na exportação, tem mais de %d KB", cleanName(name), maxUploadSize>>10)
		}
		if len(out) == room {
			drop()
			return nil, fmt.Errorf("no máximo %d arquivos por envio", maxUploadFiles)
		}
		rc, err := f.Open()
		if err != nil {
			drop()
			return nil, errExportOpen
		}
		// Read with a limit: the size in the zip's header may lie.
		b, err := io.ReadAll(io.LimitReader(rc, maxUploadSize+1))
		rc.Close()
		if err != nil || len(b) > maxUploadSize {
			wipe(b)
			drop()
			if err != nil {
				return nil, errExportOpen
			}
			return nil, fmt.Errorf("%s, na exportação, tem mais de %d KB", cleanName(name), maxUploadSize>>10)
		}
		project := ""
		if p := strings.Split(strings.Trim(strings.ReplaceAll(f.Name, `\`, "/"), "/"), "/"); len(p) > 1 {
			project = p[0]
		}
		out = append(out, exportedFile{name: name, project: project, data: b})
	}
	if len(out) == 0 {
		return nil, errExportOpen
	}
	return out, nil
}

// splitExportName reads "<projeto>.<nome>.age" (doc 06 §33.2).
func splitExportName(sent string) (project, name string) {
	base := strings.TrimSuffix(cleanName(sent), ".age")
	if i := strings.Index(base, ".env"); i > 0 {
		return base[:i], base[i:]
	}
	return "", base
}

// projectNamed is the registry project called name, for the suggestion of
// Conferir; "" when there is none.
func (s *Server) projectNamed(name string) string {
	if s.Registry == nil || strings.TrimSpace(name) == "" {
		return ""
	}
	for _, p := range s.Registry().Projects {
		if strings.EqualFold(strings.TrimSpace(p.Name), strings.TrimSpace(name)) {
			return p.ID
		}
	}
	return ""
}
