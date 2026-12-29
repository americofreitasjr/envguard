package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/americofreitasjr/envguard/internal/homepage"
	"os"
	"path/filepath"
	"strings"

	"github.com/americofreitasjr/envguard/internal/audit"
	"github.com/americofreitasjr/envguard/internal/gitinfo"
	"github.com/americofreitasjr/envguard/internal/projects"
	"github.com/americofreitasjr/envguard/internal/request"
	"github.com/americofreitasjr/envguard/internal/vault"
)

// Excluir arquivos protegidos (doc 06 §16, R29): one full authentication for
// the list, then each file leaves. In the vault, the removal is a commit and
// the earlier versions stay in its history. Nothing is decrypted.

// deleteInfo says where file is and, for a file in a project folder that git
// does not track, that it will not come back.
func (a *App) deleteInfo(file string) (where, warn string) {
	if rel, ok := a.shownInVault(file); ok {
		if strings.HasPrefix(rel, projects.OrganizeDir+"/") {
			return "no cofre, sem projeto", ""
		}
		return "no cofre", ""
	}
	dir, name := filepath.Split(file)
	if !a.inProjectGit(dir, name) {
		return "na pasta do projeto", "não está no git do projeto: não volta depois de excluído"
	}
	return "na pasta do projeto", ""
}

// shownInVault is where file is in the vault, for the words of a page: the
// path as it is written answers without opening the folders, which Windows
// takes long to do for each file (doc 06 §67). What is done to a file is
// always checked by Contains.
func (a *App) shownInVault(file string) (string, bool) {
	dir := a.vaultDir()
	if rel, err := filepath.Rel(dir, file); dir != "" && err == nil && rel != "." && filepath.IsLocal(rel) {
		return filepath.ToSlash(rel), true
	}
	return (&vault.Repo{Dir: dir}).Contains(file)
}

// inProjectGit reports whether git tracks name in dir. In the home, by the
// git queue's answers (doc 06 §25.8); not answered yet counts as not
// tracked, so the warning is never missing.
func (a *App) inProjectGit(dir, name string) bool {
	book, ok := a.gitSource().(*gitinfo.Book)
	if !ok {
		_, err := runGit(dir, "ls-files", "--error-unmatch", "--", name)
		return err == nil
	}
	root := book.Toplevel(dir)
	if root == "" {
		return false
	}
	rel := projects.RelPath(root, filepath.Join(dir, name))
	st := book.FilesState(root, []string{rel})
	k := gitinfo.Key(rel)
	return book.Answered(root, rel) && !st.Untracked[k] && !st.Ignored[k]
}

// deleteFiles asks for approval and deletes files. It runs from the home,
// in its window (doc 06 §29.2): the result goes back to Projetos; it also
// reports on stderr, like Remover do cofre.
func (a *App) deleteFiles(w *homepage.Window, files []string) (string, error) {
	var msg string
	return a.withHomeWindow(w, "", "nada foi excluído", func(b *App) int {
		var err error
		msg, err = b.deleteNow(files)
		if err != nil {
			fmt.Fprintf(b.stderr(), "erro: nada foi excluído: %v\n", err)
			return 1
		}
		fmt.Fprintln(b.stdout(), msg)
		return 0
	})
}

// deleteNow deletes files after the approval and says how many went.
func (a *App) deleteNow(files []string) (string, error) {
	if len(files) == 0 {
		return "", errors.New("nenhum arquivo escolhido")
	}
	for _, f := range files {
		if !filepath.IsAbs(f) {
			return "", fmt.Errorf("arquivo inválido: %s", f)
		}
		if _, _, err := readEnc(f); err != nil {
			return "", err
		}
	}
	dev := a.loadDevice()
	if dev == nil {
		return "", errors.New("este computador ainda não foi configurado")
	}
	req, err := a.pageReq(request.NewBatchWith("delete", files, []string{"excluir", fmt.Sprint(len(files))}, a.reqGit()))
	if err != nil {
		return "", fmt.Errorf("erro ao preparar pedido: %v", err)
	}
	log := audit.Open(a.auditPath())
	if err := log.Append("requested", req.ID, req.AuditFields()); err != nil {
		return "", fmt.Errorf("não foi possível gravar a auditoria (%v)", err)
	}
	// Full authentication, never the window without reauthentication (decision 16).
	grant, err := a.releaser(dev.Config).Release(a.baseCtx(), req)
	if err != nil {
		a.releaseFailed(log, req.ID, err)
		return "", errors.New("o pedido não foi aprovado")
	}
	if err := log.Append("approved", req.ID, grant.AuditFields()); err != nil {
		return "", fmt.Errorf("não foi possível gravar a auditoria (%v)", err)
	}
	repo := a.vaultRepo(dev)
	var rels, left []string
	gone := 0
	for _, ref := range req.Files {
		data, err := os.ReadFile(ref.Path)
		if err != nil {
			fmt.Fprintf(a.stderr(), "EnvGuard: %s não existe mais; nada a excluir\n", ref.Path)
			continue
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != ref.SHA256 {
			// Changed after the request: what was approved is not this file.
			_ = log.Append("error", req.ID, map[string]any{"file": ref.Path, "error": "arquivo alterado depois do pedido"})
			fmt.Fprintf(a.stderr(), "EnvGuard: %s mudou depois do pedido e não foi excluído\n", filepath.Base(ref.Path))
			continue
		}
		where, _ := a.deleteInfo(ref.Path)
		if err := os.Remove(ref.Path); err != nil {
			fmt.Fprintf(a.stderr(), "EnvGuard: não foi possível excluir %s: %v\n", ref.Path, err)
			continue
		}
		gone++
		fields := map[string]any{"file": ref.Path, "where": where}
		if ref.Tag != "" {
			fields["tag"] = ref.Tag
		}
		if rel, ok := repo.Contains(ref.Path); ok {
			rels = append(rels, rel)
			left = append(left, ref.Path)
			fields["vault"] = rel
		}
		_ = log.Append("deleted", req.ID, fields)
	}
	if len(rels) > 0 {
		msg := "excluir " + rels[0]
		if len(rels) > 1 {
			msg = fmt.Sprintf("excluir %d arquivos", len(rels))
		}
		if a.send != nil {
			a.send.commit(msg, rels...) // the git queue commits and sends (doc 06 §25.8)
		} else if err := repo.Commit(msg, rels); err != nil {
			fmt.Fprintf(a.stderr(), "aviso: os arquivos saíram, mas o commit no cofre falhou: %v\n", err)
		} else if err := repo.PushQuiet(); err != nil {
			fmt.Fprintf(a.stderr(), "aviso: exclusão gravada no cofre, mas não enviada ao repositório privado (%v); vai no próximo envio\n", err)
		}
	}
	a.forgetFiles(left...)
	fmt.Fprintf(a.stderr(), "EnvGuard: %d de %s %s.\n", gone, count(len(req.Files), "arquivo", "arquivos"), plural(gone, "excluído", "excluídos"))
	if gone == 0 {
		return "", errors.New("nenhum arquivo foi excluído")
	}
	msg := fmt.Sprintf("%d de %s %s. Para reimportar, use Segredos → Variáveis → Enviar.", gone, count(len(req.Files), "arquivo", "arquivos"), plural(gone, "excluído", "excluídos"))
	if gone == 1 && len(req.Files) == 1 {
		msg = "Arquivo excluído. Para reimportar, use Segredos → Variáveis → Enviar."
	}
	return msg, nil
}
