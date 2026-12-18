package notify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// StatusSuffix is the path, under an approval page, that says whether the
// request still waits: {"esperando":true}. Nothing else, nothing sensitive.
const StatusSuffix = "/estado"

// approvalPage is the only address the envguard: link opens: an approval page
// on this computer (/a/ followed by its random 32-character part).
var approvalPage = regexp.MustCompile(`^http://(127\.0\.0\.1|localhost):([0-9]{1,5})/a/([0-9a-f]{32})$`)

// ErrRefused: the address is not an approval page of this computer, or the
// request no longer waits. The link does nothing.
var ErrRefused = errors.New("endereço recusado")

// ParseApprovalURL accepts the argument of the envguard: link (with or without
// the "envguard:" prefix, as Windows passes it) and returns the approval page
// on 127.0.0.1 or localhost, as it came: the page of a passkey approval only
// works on localhost (doc 06 §21.3). Anything else is refused (T84).
func ParseApprovalURL(arg string) (string, error) {
	s := strings.TrimSpace(arg)
	if len(s) > len(Scheme())+1 && strings.EqualFold(s[:len(Scheme())+1], Scheme()+":") {
		s = s[len(Scheme())+1:]
	}
	s = strings.TrimSuffix(s, "/") // some launchers add it
	m := approvalPage.FindStringSubmatch(s)
	if m == nil {
		return "", ErrRefused
	}
	port := 0
	for _, c := range m[2] {
		port = port*10 + int(c-'0')
	}
	if port < 1 || port > 65535 || m[2][0] == '0' {
		return "", ErrRefused
	}
	return "http://" + m[1] + ":" + m[2] + "/a/" + m[3], nil
}

// loopback is the page on 127.0.0.1: the status check never depends on how
// localhost resolves.
func loopback(page string) string {
	return strings.Replace(page, "http://localhost:", "http://127.0.0.1:", 1)
}

// Waiting asks the approval page whether its request still waits.
func Waiting(ctx context.Context, page string) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, page+StatusSuffix, nil)
	if err != nil {
		return false
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var st struct {
		Waiting bool `json:"esperando"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1024)).Decode(&st); err != nil {
		return false
	}
	return st.Waiting
}

// OpenIfWaiting is the click on a notice: it opens arg only if it is an
// approval page of this computer whose request still waits. It never
// approves: the approval stays on the page.
func OpenIfWaiting(ctx context.Context, arg string, open func(string) error) error {
	page, err := ParseApprovalURL(arg)
	if err != nil {
		return err
	}
	if !Waiting(ctx, loopback(page)) {
		return ErrRefused
	}
	return open(page)
}
