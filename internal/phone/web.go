package phone

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"time"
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

// CheckPage compares the published app of the phone with the one in this
// program (R40): a page changed on the site (or not yet published for this
// version) is reported before the phone is paired, so the person knows the
// page that will hold the passkey is not the one this version knows.
func CheckPage(ctx context.Context, c *http.Client, base string) error {
	if c == nil {
		c = &http.Client{Timeout: 10 * time.Second}
	}
	for name, want := range PageFiles() {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+name, nil)
		if err != nil {
			return err
		}
		resp, err := c.Do(req)
		if err != nil {
			return fmt.Errorf("a página do celular não abriu: %w", err)
		}
		got, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		// A network failure is not a changed page: each has its own remedy.
		if err != nil {
			return fmt.Errorf("a página do celular (%s) não chegou inteira; confira a internet deste computador e tente de novo: %w", name, err)
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("a página do celular (%s) não abriu: o site respondeu %d. Tente de novo em alguns minutos", name, resp.StatusCode)
		}
		if !bytes.Equal(got, want) {
			return fmt.Errorf("a página do celular publicada (%s) não é a desta versão do EnvGuard. Atualize o EnvGuard neste computador e tente de novo; se ele já for o mais novo, não pareie agora", name)
		}
	}
	return nil
}
