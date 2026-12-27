package phone

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/americofreitasjr/envguard/internal/update"
)

// Web is the app of the phone, published by the site of the project at
// PageURL (the workflow of the pages copies this folder).
//
//go:embed web
var Web embed.FS

// PageFiles are the files of the app of the phone, by name.
func PageFiles() map[string][]byte {
	out := map[string][]byte{}
	_ = fs.WalkDir(Web, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := Web.ReadFile(p)
		if err == nil {
			out[p[len("web/"):]] = b
		}
		return err
	})
	return out
}

// PageNumber counts the changes of the page: the site never serves a page
// older than the one of this program (doc 06 §52). TestT308PageNumber fails
// when the page changes and the number does not.
const PageNumber = 1

// The list of files of the published page and its signature by the release
// key, made by the workflow of the pages (cmd/releasesign).
const (
	pageManifest  = "pagina.txt"
	pageSignature = "pagina.txt.sig"
	manifestTitle = "envguard-pagina-celular"
)

// PageManifest is what the project signs: the number of the page and the
// hash of each file.
func PageManifest(number int, files map[string][]byte) []byte {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s\n%d\n", manifestTitle, number)
	for _, n := range names {
		fmt.Fprintf(&b, "%x  %s\n", sha256.Sum256(files[n]), n)
	}
	return b.Bytes()
}

var pageFileRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// readManifest reads a list whose signature was already checked.
func readManifest(b []byte) (number int, sums map[string]string, ok bool) {
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(lines) < 3 || lines[0] != manifestTitle {
		return 0, nil, false
	}
	number, err := strconv.Atoi(lines[1])
	if err != nil {
		return 0, nil, false
	}
	sums = map[string]string{}
	for _, l := range lines[2:] {
		sum, name, found := strings.Cut(l, "  ")
		if !found || len(sum) != 2*sha256.Size || !pageFileRe.MatchString(name) {
			return 0, nil, false
		}
		sums[name] = sum
	}
	return number, sums, sums["index.html"] != "" && sums["app.js"] != ""
}

// errStatus is an answer of the site other than 200.
type errStatus struct {
	name   string
	status int
}

func (e errStatus) Error() string {
	return fmt.Sprintf("a página do celular (%s) não abriu: o site respondeu %d. Tente de novo em alguns minutos", e.name, e.status)
}

func getPageFile(ctx context.Context, c *http.Client, base, name string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+name, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("a página do celular não abriu: %w", err)
	}
	defer resp.Body.Close()
	got, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	// A network failure is not a changed page: each has its own remedy.
	if err != nil {
		return nil, fmt.Errorf("a página do celular (%s) não chegou inteira; confira a internet deste computador e tente de novo: %w", name, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errStatus{name, resp.StatusCode}
	}
	return got, nil
}

// CheckPage tells, before a phone is paired, whether the published page that
// will hold the passkey is the project's (R40): the same as the one in this
// program or, when it changed since, one signed by the project and not older
// (doc 06 §52). There is one page for every version of EnvGuard.
func CheckPage(ctx context.Context, c *http.Client, base string) error {
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	got := map[string][]byte{}
	var status errStatus
	var missing, different error
	for name, want := range PageFiles() {
		b, err := getPageFile(ctx, c, base, name)
		if errors.As(err, &status) { // a newer page may not have it any more
			missing = err
			continue
		}
		if err != nil {
			return err
		}
		got[name] = b
		if !bytes.Equal(b, want) && different == nil {
			different = fmt.Errorf("a página do celular publicada (%s) não é a desta versão do EnvGuard e não tem a assinatura do projeto. Atualize o EnvGuard neste computador e tente de novo; se ele já for o mais novo, não pareie agora", name)
		}
	}
	if different == nil {
		different = missing
	}
	if different == nil {
		return nil
	}
	list, err := getPageFile(ctx, c, base, pageManifest)
	if err != nil {
		return orDifferent(err, different)
	}
	sig, err := getPageFile(ctx, c, base, pageSignature)
	if err != nil {
		return orDifferent(err, different)
	}
	if !update.SignedByProject(list, sig) {
		return different
	}
	number, sums, ok := readManifest(list)
	if !ok {
		return different
	}
	if number < PageNumber {
		return errors.New("a página do celular publicada é mais antiga que a desta versão do EnvGuard. Tente de novo em alguns minutos; se continuar, não pareie agora")
	}
	for name, sum := range sums {
		b, have := got[name]
		if !have {
			if b, err = getPageFile(ctx, c, base, name); err != nil {
				return err
			}
		}
		if fmt.Sprintf("%x", sha256.Sum256(b)) != sum {
			return fmt.Errorf("a página do celular publicada (%s) não confere com a assinatura do projeto. Se ela acabou de mudar, o site leva alguns minutos: tente de novo; se continuar, não pareie agora", name)
		}
	}
	return nil
}

// orDifferent: a page without the signature is only a different page; a
// network failure says so.
func orDifferent(err, different error) error {
	if errors.As(err, new(errStatus)) {
		return different
	}
	return err
}
