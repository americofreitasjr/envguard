package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/envfile"
	"github.com/americofreitasjr/envguard/internal/export"
	"github.com/americofreitasjr/envguard/internal/keystore"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/release"
	"github.com/americofreitasjr/envguard/internal/request"
)

// Export operations (doc 01 §10.8).
const (
	opExport    = "export"     // one file, from the editor
	opExportAll = "export_all" // several files, from the home index
)

// exportReleaser always authenticates: the reauthentication window never applies
// to an export.
func (a *App) exportReleaser(cfg keystore.Config, cont release.Continuation) release.Releaser {
	if a.ExportReleaser != nil {
		return a.ExportReleaser(cfg, cont)
	}
	return a.defaultReleaser(cfg, cont)
}

// exportFiles asks for a release of op over files, then serves the export page.
// It blocks until the export ends and returns a short result for the terminal.
func (a *App) exportFiles(ctx context.Context, op string, files []string, origin string) (string, error) {
	if len(files) == 0 {
		return "", errors.New("nenhum arquivo escolhido")
	}
	path := a.devicePath()
	if path == "" {
		return "", errors.New("não foi possível achar a pasta de configuração deste computador")
	}
	dev, err := keystore.Load(path)
	if err != nil {
		return "", fmt.Errorf("configuração deste computador: %w", err)
	}
	id, err := dev.AgeIdentity()
	if err != nil {
		return "", err
	}

	abs := make([]string, 0, len(files))
	parsed := map[string]*envfile.File{}
	for _, f := range files {
		p, err := filepath.Abs(f)
		if err != nil {
			return "", err
		}
		if _, dup := parsed[p]; dup {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("ler %s: %w", p, err)
		}
		enc, err := envfile.ParseEnc(data)
		if err != nil {
			return "", fmt.Errorf("interpretar %s: %w", p, err)
		}
		if keys := enc.PlainKeys(); len(keys) > 0 {
			return "", fmt.Errorf("%s tem valores sem cifra (%s); proteja de novo na home: Projetos → Proteger", p, strings.Join(keys, ", "))
		}
		abs = append(abs, p)
		parsed[p] = enc
	}

	var req *request.Request
	if op == opExport {
		if len(abs) != 1 {
			return "", errors.New("a exportação pelo editor é de um arquivo só")
		}
		req, err = request.New(op, abs[0], nil)
	} else {
		req, err = request.NewBatch(op, abs, nil)
	}
	if err != nil {
		return "", fmt.Errorf("preparar pedido: %w", err)
	}
	if origin != "" {
		req.Origin = append([]string{origin}, req.Origin...)
	}
	hashes := map[string]string{}
	if len(req.Files) > 0 {
		for _, fr := range req.Files {
			hashes[fr.Path] = fr.SHA256
		}
	} else {
		hashes[abs[0]] = req.FileSHA256
	}

	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return "", errors.New("auditoria indisponível")
	}

	var result string
	cont := func(ctx context.Context, g *release.Grant, mount release.Mount, base string) (string, <-chan error, error) {
		if g == nil || g.Method == release.MethodConfirm {
			return "", nil, &release.DenyError{Reason: "exportação exige autenticação completa"}
		}
		if err := log.Append("approved", req.ID, g.AuditFields()); err != nil {
			return "", nil, errors.New("auditoria indisponível")
		}
		var items []export.Item
		var names []string
		for _, p := range abs {
			cur, err := os.ReadFile(p)
			if err != nil || sha256Hex(cur) != hashes[p] {
				return "", nil, &release.DenyError{Reason: "arquivo alterado após a aprovação"}
			}
			kvs, err := parsed[p].DecryptAll(id)
			if err != nil {
				return "", nil, fmt.Errorf("decifrar %s: %w", p, err)
			}
			items = append(items, export.Item{ZipPath: zipPath(p), Source: p, Values: kvs})
			for _, kv := range kvs {
				names = append(names, kv.Key)
			}
		}
		s := &export.Session{
			Items:  items,
			Single: op == opExport,
			Back:   a.lend.handed(),
			Done: func(format, filename string) error {
				if err := log.Append("exported", req.ID, map[string]any{
					"format": format, "filename": filename, "files": abs, "vars": dedupeStrings(names),
				}); err != nil {
					return errors.New("auditoria indisponível")
				}
				result = fmt.Sprintf("%s (%s, %d arquivo(s))", filename, formatLabel(format), len(abs))
				return nil
			},
		}
		return s.Continue(ctx, g, mount, base)
	}

	_, err = a.exportReleaser(dev.Config, cont).Release(ctx, req)
	switch {
	case errors.Is(err, export.ErrCancelled):
		_ = log.Append("cancelled", req.ID, nil)
		return "exportação cancelada; nada foi baixado", nil
	case errors.Is(err, export.ErrExpired):
		_ = log.Append("expired", req.ID, map[string]any{"reason": err.Error()})
		return "", err
	case err != nil:
		a.recordReleaseError(log, req.ID, err)
		return "", err
	}
	if result == "" {
		return "nada foi baixado", nil
	}
	return "exportado " + result, nil
}

// recordReleaseError writes the audit event for a failed release, like releaseFailed,
// without printing (the caller decides where the message goes).
func (a *App) recordReleaseError(log *audit.Log, reqID string, err error) {
	switch {
	case errors.Is(err, release.ErrExpired):
		_ = log.Append("expired", reqID, map[string]any{"reason": err.Error()})
	case errors.Is(err, release.ErrDenied):
		reason := "negado"
		var de *release.DenyError
		if errors.As(err, &de) {
			reason = de.Reason
		}
		_ = log.Append("denied", reqID, map[string]any{"reason": reason})
		a.lend.noteDenied(reason)
	default:
		_ = log.Append("error", reqID, map[string]any{"error": err.Error()})
	}
}

func formatLabel(f string) string {
	if f == export.FormatPlain {
		return "texto puro"
	}
	return "cifrado com senha"
}

// zipPath names a file inside the export: "<project>/<path without .enc>".
func zipPath(file string) string {
	dir := filepath.Dir(file)
	root := gitRoot(dir)
	if root == "" {
		root = dir
	}
	rel := projects.RelPath(root, file)
	return filepath.Base(root) + "/" + strings.TrimSuffix(filepath.ToSlash(rel), ".enc")
}
