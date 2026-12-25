package release

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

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
	// "tentar" (wrong code: Message and AttemptsLeft), "encerrado" (already
	// answered) or "erro".
	Result       string `json:"resultado"`
	Title        string `json:"titulo,omitempty"`
	Message      string `json:"mensagem,omitempty"`
	Next         string `json:"endereco,omitempty"`
	AttemptsLeft int    `json:"tentativas,omitempty"`
	// Wait is how many seconds until the next code, when the code typed was
	// already used (doc 06 §29.6): the page counts down and clears the field.
	Wait int `json:"espera,omitempty"`
	// Back is the home's address when the page went to the home's own window
	// (doc 06 §27.3): the script goes there instead of closing the window.
	Back string `json:"volta,omitempty"`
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
	writeResultPageBack(w, status, d.Title, d.Message, d.Back)
}

// answeredMsg says the request was already answered (doc 06 §19.3); the
// result page drops "Pode fechar esta janela." when it goes back to the home.
const answeredMsg = "Este pedido já foi respondido. Pode fechar esta janela."

// writeAnswered answers a page opened or a click sent after the decision: the
// page says so, with the way back to the home if it went to the home's window,
// instead of showing the form again as if the request still waited.
func writeAnswered(w http.ResponseWriter, r *http.Request, back string) {
	writeDecision(w, r, http.StatusConflict, decision{Result: "encerrado", Title: "Pedido encerrado", Message: answeredMsg, Back: back})
}

// backTo is the home's address for the page at approvalURL (doc 06 §27.3),
// set only when that page went to the home's own window; "" otherwise, and
// the page closes itself as before (§19.3). The address comes from the
// process that asked (back), never from the page or the request, and only a
// local address is accepted.
func backTo(back func(approvalURL string) string, approvalURL string) string {
	if back == nil {
		return ""
	}
	u := back(approvalURL)
	if !LocalPage(u) {
		return ""
	}
	return u
}

// LocalPage says whether u is a page of this computer that the EnvGuard
// serves: http on 127.0.0.1 or localhost, with a port and a path.
func LocalPage(u string) bool {
	for _, p := range []string{"http://127.0.0.1:", "http://localhost:"} {
		rest, ok := strings.CutPrefix(u, p)
		if !ok {
			continue
		}
		port, path, ok := strings.Cut(rest, "/")
		if !ok || port == "" || strings.ContainsAny(path, " \"'<>\\\r\n\t") {
			return false
		}
		for _, c := range port {
			if c < '0' || c > '9' {
				return false
			}
		}
		return true
	}
	return false
}

// writeStatus is GET …/estado: whether the request still waits. The
// envguard: link checks it before opening the page again (§19.3). It carries
// nothing about the request; note is why the phone cannot answer.
func writeStatus(w http.ResponseWriter, r *http.Request, waiting bool, final *decision, note string) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	out := struct {
		Waiting  bool      `json:"esperando"`
		Decision *decision `json:"decisao,omitempty"`
		Note     string    `json:"aviso,omitempty"`
	}{Waiting: waiting, Decision: final, Note: note}
	writeJSON(w, http.StatusOK, out)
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

// notFoundMsg is the page of an address that is not of the open request
// (achado 9 da QA): the same "Página não encontrada" of the setup, in
// Portuguese, instead of the browser's error page.
const notFoundMsg = "Este endereço não é de um pedido em aberto. Quando o EnvGuard precisa de uma aprovação, ele abre a página certa sozinho."

func writeNotFound(w http.ResponseWriter) {
	writeResultPage(w, http.StatusNotFound, "Página não encontrada", notFoundMsg)
}
