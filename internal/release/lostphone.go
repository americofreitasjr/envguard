package release

import (
	"context"
	_ "embed"
	"html/template"
	"net/http"
	"sync"
	"time"

	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/webui"
)

//go:embed phone_lost.html
var phoneLostHTML string

var phoneLostTmpl = template.Must(template.New("perdi").Funcs(webui.Funcs()).Parse(phoneLostHTML))

// LostPhone is what the last page of Perdi o celular says (doc 06 §46.1).
type LostPhone struct {
	Name, Old string // the phone that approves now, and who left
	Computer  string // as the keys in the phone name it
	Reserve   string // "Windows Hello", "Touch ID"
	Today     string // the date in the name of the new key
	Left      string // files that no longer open, "" for none
	// Back gives the home's address, "" outside its window.
	Back func() string
}

// lostDoneWait is how long the last page has to load.
const lostDoneWait = 15 * time.Second

// LostDone makes the change once the recovery key was accepted, and shows the
// page that says what to do next. An error of change shows on the page.
func LostDone(l LostPhone, change func(*Grant) error) Continuation {
	return func(ctx context.Context, g *Grant, mount Mount, base string) (string, <-chan error, error) {
		if err := change(g); err != nil {
			return "", nil, err
		}
		back := ""
		if l.Back != nil && LocalPage(l.Back()) {
			back = l.Back()
		}
		done := make(chan error, 1)
		var once sync.Once
		end := func() { once.Do(func() { done <- nil }) }
		time.AfterFunc(lostDoneWait, end)
		mount("/", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_ = phoneLostTmpl.Execute(w, map[string]any{"L": l, "Site": phone.RPID, "Back": back})
			end()
		})
		return base + "/", done, nil
	}
}
