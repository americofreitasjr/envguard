package setup

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/americofreitasjr/envguard/internal/keyplace"
)

// T327 (doc 06 §56): o passo 3 pergunta onde guardar; nada é criado antes; não
// conclui sem escolher; "Outra pasta…" lista pastas; um lugar que falha deixa
// escolher outro (ou seguir sem a chave); a segunda cópia usa o mesmo caminho.
func TestT327SetupChoosesPlace(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	const drive, full = "/media/ana/KINGSTON", "/media/ana/CHEIO"
	var dirs []string
	srv := &Server{Now: func() time.Time { return now },
		Places: func() []keyplace.Place {
			return []keyplace.Place{{Kind: keyplace.Removable, Name: "Pendrive KINGSTON", Path: drive, Text: "Fica fora do computador quando você tirar.", Recommended: true},
				{Kind: keyplace.Cloud, Name: "Google Drive", Path: full, Text: "A pasta também abre neste computador. Prefira uma que fique trancada."},
				{Kind: keyplace.Local, Name: "Downloads", Path: "/home/ana/Downloads", Text: "Fica neste computador até você levar para outro lugar."}}
		},
		Browse: func(d string) any {
			return struct {
				Dir, Up, Error string
				Crumbs, Dirs   []struct{ Name, Path string }
				More           int
			}{Dir: "/home/ana" + d, Dirs: []struct{ Name, Path string }{{"cofre-pessoal", "/home/ana/cofre-pessoal"}}}
		},
		CheckFolder: func(d string) (string, error) {
			if d != "/home/ana/cofre-pessoal" {
				return "", errors.New("a pasta não existe")
			}
			return d, nil
		},
	}
	res, err := run2(t, srv, func(dir string) (string, bool, error) {
		dirs = append(dirs, dir)
		if dir == full {
			return "", false, errors.New("disco cheio")
		}
		return dir + "/recuperacao-envguard-release-NOTE-ANA-windows-2026-12-28-1016.txt", dir == drive, nil
	}, func(h *harness) {
		page := enrollTOTP(t, h, now)
		shot(t, "setup-onde", page)
		if len(dirs) != 0 || !strings.Contains(page, "Onde guardar a chave de recuperação?") || !strings.Contains(page, "recomendado") || strings.Contains(page, "Último passo") {
			t.Fatalf("passo 3: %v %s", dirs, page)
		}
		if _, page = h.post("recovery", url.Values{"action": {"finish"}}); !strings.Contains(page, "Escolha onde guardar") {
			t.Fatal("concluiu sem escolher")
		}
		resp, err := h.client.Get(h.page + "?pasta=")
		if err != nil {
			t.Fatal(err)
		}
		page = readAll(resp)
		if !strings.Contains(page, "cofre-pessoal") || !strings.Contains(page, "Guardar nesta pasta") {
			t.Fatalf("seletor: %s", page)
		}
		shot(t, "setup-pasta", page)
		if _, page = h.post("recovery", url.Values{"action": {"guardar"}, "lugar": {"/etc"}}); !strings.Contains(page, "a pasta não existe") || len(dirs) != 0 {
			t.Fatalf("pasta recusada: %v", dirs)
		}
		if _, page = h.post("recovery", url.Values{"action": {"guardar"}, "lugar": {full}}); !strings.Contains(page, "disco cheio") || !strings.Contains(page, "Continuar sem a chave") {
			t.Fatal("a falha não apareceu")
		}
		if _, page = h.post("recovery", url.Values{"action": {"guardar"}, "lugar": {drive}}); !strings.Contains(page, "guardada e conferida") || !strings.Contains(page, "Agora tire o pendrive") || strings.Contains(page, "Já guardei") {
			t.Fatalf("pendrive: %s", page)
		}
		shot(t, "setup-guardada", page)
		if _, page = h.post("recovery", url.Values{"action": {"outro"}}); !strings.Contains(page, "Onde guardar") {
			t.Fatal("segunda cópia")
		}
		_, page = h.post("recovery", url.Values{"action": {"guardar"}, "lugar": {"/home/ana/cofre-pessoal"}})
		if strings.Contains(page, "Agora tire o pendrive") {
			t.Fatal("a segunda cópia não está no pendrive")
		}
		h.post("recovery", url.Values{"action": {"finish"}})
	})
	if err != nil || filepath.ToSlash(filepath.Dir(res.RecoveryPath)) != "/home/ana/cofre-pessoal" || res.RecoveryRemovable {
		t.Fatalf("%+v %v", res, err)
	}
	if want := []string{full, drive, "/home/ana/cofre-pessoal"}; strings.Join(dirs, " ") != strings.Join(want, " ") {
		t.Fatalf("lugares: %v", dirs)
	}
}

// shot writes the page in the folder of EG_TELAS, for the manual.
func shot(t *testing.T, name, page string) {
	t.Helper()
	if d := os.Getenv("EG_TELAS"); d != "" {
		_ = os.WriteFile(filepath.Join(d, name+".html"), []byte(page), 0o600)
	}
}
