package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// T310 (doc 06 §10): the list of versions grows with the files of each
// release; 30 releases of 20 files with long notes (about 3 MB, three times
// what GitHub answers today) still tell the newest version.
func TestT310LongList(t *testing.T) {
	type asset map[string]string
	var list []map[string]any
	for i := 30; i > 0; i-- {
		var as []asset
		for j := 0; j < 20; j++ {
			as = append(as, asset{"name": "arquivo", "browser_download_url": "https://exemplo.test/x", "resto": strings.Repeat("x", 4500)})
		}
		list = append(list, map[string]any{"tag_name": "v1." + string(rune('0'+i/10)) + string(rune('0'+i%10)) + ".0", "assets": as, "body": strings.Repeat("n", 10000)})
	}
	list[0]["tag_name"] = "v2.0.0"
	body, _ := json.Marshal(list)
	if len(body) < 2<<20 {
		t.Fatalf("lista curta demais para o teste: %d", len(body))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(body) }))
	defer srv.Close()
	old := API
	API = srv.URL
	defer func() { API = old }()
	rel, err := Latest(context.Background(), srv.Client(), "0.5.0")
	if err != nil || rel == nil || rel.Version != "2.0.0" {
		t.Fatalf("%v %v", rel, err)
	}
}
