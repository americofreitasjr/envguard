package cli

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/americofreitasjr/envguard/internal/envfile"
)

// maxEncRead bounds what is read to find a file's tag.
const maxEncRead = 1 << 20

// protectedFile is one protected file of a project, with its tag (doc 06 §15).
type protectedFile struct {
	Name   string
	Tag    string
	Target encTarget
}

// readEnc reads a protected file, refusing anything without the EnvGuard header.
func readEnc(path string) (*envfile.File, []byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxEncRead+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > maxEncRead || !envfile.IsEnc(data) {
		return nil, nil, fmt.Errorf("%s não é um arquivo protegido pelo EnvGuard", filepath.Base(path))
	}
	enc, err := envfile.ParseEnc(data)
	if err != nil {
		return nil, nil, err
	}
	return enc, data, nil
}

// encNames lists the *.enc files in dir that start with the EnvGuard header
// (doc 06 §15.5). Only the start of each file is read.
func encNames(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".enc") {
			continue
		}
		if isEncFile(filepath.Join(dir, e.Name())) {
			out = append(out, e.Name())
		}
	}
	return out
}

// isEncFile reads only the first bytes of path to check the header.
func isEncFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 256)
	n, _ := io.ReadFull(f, head)
	return envfile.IsEnc(head[:n])
}

// projectFiles lists the protected files of the folder dir: the ones in the
// folder and its place in the vault, the folder's copy first (doc 05 §4).
func (a *App) projectFiles(dir string) []protectedFile {
	names := map[string]bool{}
	for _, n := range encNames(dir) {
		names[n] = true
	}
	if vt, ok := a.vaultTarget(filepath.Join(dir, "x.enc")); ok {
		for _, n := range encNames(filepath.Dir(vt.Path)) {
			names[n] = true
		}
	}
	var out []protectedFile
	for n := range names {
		t, err := a.resolveEnc(filepath.Join(dir, n))
		if err != nil {
			continue
		}
		enc, _, err := readEnc(t.Path)
		if err != nil {
			continue
		}
		out = append(out, protectedFile{Name: n, Tag: enc.Tag(), Target: t})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func tagList(files []protectedFile) []string {
	var tags []string
	for _, f := range files {
		if f.Tag != "" {
			tags = append(tags, f.Tag)
		}
	}
	sort.Strings(tags)
	return tags
}

// resolveTag picks the file of the current folder's project with tag (doc 06
// §15.4). No file, or more than one, is an error that lists the options: the
// CLI never chooses on its own.
func (a *App) resolveTag(tag string) (encTarget, error) {
	files := a.projectFiles(a.cwd())
	var hits []string
	var hit encTarget
	for _, f := range files {
		if f.Tag == tag {
			hits = append(hits, f.Name)
			hit = f.Target
		}
	}
	switch {
	case len(hits) == 1:
		return hit, nil
	case len(hits) > 1:
		return encTarget{}, fmt.Errorf("mais de um arquivo tem a tag %s (%s); troque a tag de um deles na home: Projetos → Trocar tag", tag, strings.Join(hits, ", "))
	}
	if tags := tagList(files); len(tags) > 0 {
		return encTarget{}, fmt.Errorf("nenhum arquivo deste projeto tem a tag %s; este projeto tem: %s", tag, strings.Join(tags, ", "))
	}
	if len(files) > 0 {
		return encTarget{}, fmt.Errorf("nenhum arquivo deste projeto tem a tag %s; dê a tag na home: Projetos → Trocar tag", tag)
	}
	return encTarget{}, fmt.Errorf("este projeto não tem arquivos protegidos; proteja na home: Projetos → Proteger")
}

// tagOwner returns the name of another file of dir's project that already has
// tag, or "".
func (a *App) tagOwner(dir, tag, except string) string {
	if tag == "" {
		return ""
	}
	for _, f := range a.projectFiles(dir) {
		if f.Tag == tag && f.Name != except {
			return f.Name
		}
	}
	return ""
}

// noDefaultHint explains, when .env.enc is missing but the project has tagged
// files, that a tag must be given (decision 14).
func (a *App) noDefaultHint(cmd string) string {
	tags := tagList(a.projectFiles(a.cwd()))
	if len(tags) == 0 {
		return ""
	}
	return fmt.Sprintf("este projeto não tem .env.enc; escolha pela tag: envguard %s <tag> (tags: %s)", cmd, strings.Join(tags, ", "))
}

// looksLikeTag tells a tag from a file name in "edit <arg>": names have a dot
// or a path separator, tags never do.
func looksLikeTag(arg string) bool {
	return !strings.ContainsAny(arg, `./\`) && envfile.IsTag(strings.ToLower(arg))
}

// pickEnc chooses the file of run: by tag, by -f, or the default .env.enc.
func (a *App) pickEnc(file, tag string, explicit bool, cmd string) (encTarget, error) {
	if tag != "" {
		return a.resolveTag(tag)
	}
	t, err := a.resolveEnc(file)
	if err != nil && !explicit {
		if hint := a.noDefaultHint(cmd); hint != "" {
			return encTarget{}, fmt.Errorf("%s", hint)
		}
	}
	return t, err
}

// flagSet reports whether the flag name was given on the command line.
func flagSet(fs interface{ Visit(func(*flag.Flag)) }, name string) bool {
	found := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == name {
			found = true
		}
	})
	return found
}
