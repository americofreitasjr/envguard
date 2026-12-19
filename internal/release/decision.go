package release

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/americofreitasjr/envguard/internal/webui"
)

// The approval page sends Autorizar and Negar by fetch, without changing page,
// so that it can close its own window at the end (doc 06 §19.3: a window
// only closes itself if its address never changed). Without the script, the
// forms post as before and the window stays with the result.
//
// The script is the webui bundle (doc 06 §27.2), turned on by
// data-eg="aprovar", the only script on the page and allowed in the CSP by
// its hash. The "aprovar" behavior and writeDecision are the reusable point:
// the passkey (§21) sends its answer the same way.

// approveScriptHash is the CSP source that allows the webui bundle and nothing else.
var approveScriptHash = webui.Source()

// fetchHeader marks a decision sent by the page's script; the answer is JSON.
const fetchHeader = "X-EnvGuard"

func wantsJSON(r *http.Request) bool { return r.Header.Get(fetchHeader) == "fetch" }

// decision is the JSON answer to the script.
type decision struct {
	// Result: "autorizado", "negado", "continuar" (go to Next: the editor),
	// "tentar" (wrong code: Message and AttemptsLeft) or "erro".
	Result       string `json:"resultado"`
	Title        string `json:"titulo,omitempty"`
	Message      string `json:"mensagem,omitempty"`
	Next         string `json:"endereco,omitempty"`
	AttemptsLeft int    `json:"tentativas,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeDecision answers a decision: JSON to the script, the result page (or
// the redirect to the editor) to a plain form.
func writeDecision(w http.ResponseWriter, r *http.Request, status int, d decision) {
	if wantsJSON(r) {
		writeJSON(w, status, d)
		return
	}
	if d.Result == "continuar" {
		http.Redirect(w, r, d.Next, http.StatusSeeOther)
		return
	}
	writeResultPage(w, status, d.Title, d.Message)
}

// writeStatus is GET …/estado: whether the request still waits. The
// envguard: link checks it before opening the page again (§19.3). It carries
// nothing about the request.
func writeStatus(w http.ResponseWriter, r *http.Request, waiting bool) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"esperando": waiting})
}

// startNotice calls notify, if set, next to the opening of the page and
// without waiting for it; the context ends with the request.
func startNotice(ctx context.Context, notify func(ctx context.Context, approvalURL string), approvalURL string) context.CancelFunc {
	if notify == nil {
		return func() {}
	}
	nctx, cancel := context.WithCancel(ctx)
	go notify(nctx, approvalURL)
	return cancel
}

// Result texts.
const (
	approvedMsg = "Autorizado. Pode fechar esta janela."
	// oidcDoneMsg: the login went through the Google page, so this window
	// cannot close itself (§19.3).
	oidcDoneMsg = "Pronto. Pode fechar esta janela."
)

// notifyStatusSuffix is notify.StatusSuffix (kept here to avoid the import).
const notifyStatusSuffix = "/estado"

// deniedTitle: "Negado" on the page that closes itself, "Pedido negado" on
// the result page of a plain form.
func deniedTitle(r *http.Request) string {
	if wantsJSON(r) {
		return "Negado"
	}
	return "Pedido negado"
}
