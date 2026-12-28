package request

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// fixedRequest is a request with every field filled with fictitious values,
// for the golden hash and the field-by-field tests.
func fixedRequest() *Request {
	return &Request{
		ID:              "00112233445566778899aabbccddeeff",
		Op:              "run",
		Created:         time.Date(2026, 12, 19, 10, 30, 0, 123_000_000, time.UTC),
		Host:            "maquina-canario",
		User:            "ana",
		File:            "/home/ana/projeto/.env.enc",
		FileSHA256:      strings.Repeat("ab", 32),
		Argv:            []string{"envguard", "run", "--", "printf", "%s|", "a b"},
		Cwd:             "/home/ana/projeto",
		ProjectRoot:     "/home/ana/projeto",
		GitRemote:       "https://example.invalid/ana/projeto.git",
		GitHead:         strings.Repeat("c", 40),
		GitDirty:        true,
		DirtyFiles:      []string{"main.go", "README.md"},
		ChangedVars:     []string{"-ANTIGA", "~CANARIO", "+NOVA"},
		EncUncommitted:  true,
		PlainEnvPresent: true,
		Origin:          []string{"bash", "code"},
		Files: []FileRef{
			{Path: "/home/ana/cofre/projeto/.env.enc", SHA256: strings.Repeat("01", 32), Tag: "dev", Label: "projeto · .env.enc"},
			{Path: "/home/ana/cofre/outro/.env.enc", SHA256: strings.Repeat("02", 32)},
		},
		Vault:      "projeto/.env.enc",
		Twin:       "/home/ana/projeto/.env.enc",
		Tag:        "dev",
		Default:    true,
		ByDefault:  true,
		DefaultWas: ".env.qa.enc",
		Project:    "Projeto Canário",
	}
}

// TestHashGolden pins the canonical form of the request: the approval page
// and the audit log carry this hash, and the OIDC nonce is this hash. A
// change here changes what the person approves; update the golden values
// only on purpose (and say so in the commit).
func TestHashGolden(t *testing.T) {
	r := fixedRequest()
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	const wantJSON = `{"id":"00112233445566778899aabbccddeeff","op":"run","created":"2026-12-19T10:30:00.123Z","host":"maquina-canario","user":"ana","file":"/home/ana/projeto/.env.enc","file_sha256":"abababababababababababababababababababababababababababababababab","argv":["envguard","run","--","printf","%s|","a b"],"cwd":"/home/ana/projeto","project_root":"/home/ana/projeto","git_remote":"https://example.invalid/ana/projeto.git","git_head":"cccccccccccccccccccccccccccccccccccccccc","git_dirty":true,"dirty_files":["main.go","README.md"],"changed_vars":["-ANTIGA","~CANARIO","+NOVA"],"enc_uncommitted":true,"plain_env_present":true,"origin":["bash","code"],"files":[{"path":"/home/ana/cofre/projeto/.env.enc","sha256":"0101010101010101010101010101010101010101010101010101010101010101","tag":"dev","label":"projeto · .env.enc"},{"path":"/home/ana/cofre/outro/.env.enc","sha256":"0202020202020202020202020202020202020202020202020202020202020202"}],"vault":"projeto/.env.enc","twin":"/home/ana/projeto/.env.enc","tag":"dev","default":true,"by_default":true,"default_was":".env.qa.enc","project":"Projeto Canário"}`
	if string(b) != wantJSON {
		t.Fatalf("forma canônica mudou:\n%s\nquero\n%s", b, wantJSON)
	}
	const wantHash = "3c1c33c4d121962d5a3f4d08a2926c7eb5e9d145ad9bb77c1ce50530551d08b1"
	if got := r.Hash(); got != wantHash {
		t.Fatalf("Hash = %s, quero %s", got, wantHash)
	}

	// The smallest request: fields without omitempty still enter.
	small := &Request{Op: "config", Created: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	const wantMinHash = "1340e2fdc74092aca708b8ee15c34fb971e3d46e7cf935e7ca70f5146cf055a0"
	if got := small.Hash(); got != wantMinHash {
		b, _ := json.Marshal(small)
		t.Fatalf("Hash mínimo = %s, quero %s (%s)", got, wantMinHash, b)
	}
}

// TestHashStable: the same request gives the same hash, after a copy and
// after a JSON round trip (the request goes to the page and to the audit).
func TestHashStable(t *testing.T) {
	r := fixedRequest()
	h := r.Hash()
	if h2 := r.Hash(); h2 != h {
		t.Fatalf("hash muda entre chamadas: %s %s", h, h2)
	}
	if len(h) != 64 || strings.Trim(h, "0123456789abcdef") != "" {
		t.Fatalf("hash não é SHA-256 em hex minúsculo: %q", h)
	}
	cp := *r
	if cp.Hash() != h {
		t.Fatal("cópia com hash diferente")
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var back Request
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Hash() != h {
		t.Fatal("hash muda depois de ida e volta em JSON")
	}
	// A time in another zone is the same instant but not the same request
	// text; New always uses UTC, which is what the golden pins.
	if r.Created.Location() != time.UTC {
		t.Fatal("pedido fixo fora de UTC")
	}
}

// nonZero returns a value of type t different from its zero value and from
// other (when other is given), for the field-by-field test.
func nonZero(t *testing.T, typ reflect.Type, salt string) reflect.Value {
	t.Helper()
	switch typ {
	case reflect.TypeOf(time.Time{}):
		return reflect.ValueOf(time.Date(2031, 5, 6, 7, 8, 9, 0, time.UTC).Add(time.Duration(len(salt)) * time.Millisecond))
	case reflect.TypeOf(FileRef{}):
		return reflect.ValueOf(FileRef{Path: "/x/" + salt, SHA256: salt, Tag: "t" + salt, Label: "l" + salt})
	}
	v := reflect.New(typ).Elem()
	switch typ.Kind() {
	case reflect.Pointer:
		// Every field of the struct: TestHashCoversSSH checks one by one.
		v = reflect.New(typ.Elem())
		for i := 0; i < typ.Elem().NumField(); i++ {
			v.Elem().Field(i).Set(nonZero(t, typ.Elem().Field(i).Type, salt))
		}
	case reflect.Int:
		v.SetInt(int64(1000 + len(salt)))
	case reflect.String:
		v.SetString("canario-" + salt)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Slice:
		v = reflect.MakeSlice(typ, 1, 1)
		v.Index(0).Set(nonZero(t, typ.Elem(), salt))
	case reflect.Struct:
		for i := 0; i < typ.NumField(); i++ {
			v.Field(i).Set(nonZero(t, typ.Field(i).Type, salt))
		}
	default:
		t.Fatalf("tipo sem valor de teste: %v (acrescente em nonZero)", typ)
	}
	return v
}

// TestHashCoversEveryRequestField: every field of Request enters the hash.
// The approval page shows the request (release.pageData copies its fields);
// a field the page shows and the hash ignores could be changed after the
// approval without the person seeing it. Each field is changed alone, from
// the empty request and from the full one.
func TestHashCoversEveryRequestField(t *testing.T) {
	typ := reflect.TypeOf(Request{})
	seen := map[string]string{}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if !f.IsExported() {
			t.Errorf("campo %s não exportado: o JSON (e o hash) o ignora", f.Name)
			continue
		}
		tag := f.Tag.Get("json")
		name, _, _ := strings.Cut(tag, ",")
		if name == "-" || name == "" {
			t.Errorf("campo %s sem nome JSON explícito (%q)", f.Name, tag)
		}
		if other, dup := seen[name]; dup {
			t.Errorf("campos %s e %s com o mesmo nome JSON %q: o JSON descarta os dois", other, f.Name, name)
		}
		seen[name] = f.Name

		empty := &Request{}
		base := empty.Hash()
		changed := &Request{}
		reflect.ValueOf(changed).Elem().Field(i).Set(nonZero(t, f.Type, "a"))
		if changed.Hash() == base {
			t.Errorf("campo %s preenchido não muda o hash do pedido vazio", f.Name)
		}

		full := fixedRequest()
		fullHash := full.Hash()
		fv := reflect.ValueOf(full).Elem().Field(i)
		switch fv.Kind() {
		case reflect.Bool:
			fv.SetBool(!fv.Bool())
		default:
			fv.Set(nonZero(t, f.Type, "outro-valor"))
		}
		if full.Hash() == fullHash {
			t.Errorf("campo %s alterado não muda o hash do pedido completo", f.Name)
		}
	}
}

// TestHashCoversEveryFileRefField: the same for each file of a batch, with
// and without Label (B3 do manual): the label the page shows is in the hash.
func TestHashCoversEveryFileRefField(t *testing.T) {
	typ := reflect.TypeOf(FileRef{})
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if !f.IsExported() {
			t.Errorf("campo FileRef.%s não exportado", f.Name)
			continue
		}
		if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name == "-" || name == "" {
			t.Errorf("campo FileRef.%s sem nome JSON explícito", f.Name)
		}
		r := fixedRequest()
		h := r.Hash()
		if v := reflect.ValueOf(&r.Files[1]).Elem().Field(i); v.Kind() == reflect.Bool {
			v.SetBool(!v.Bool())
		} else {
			v.SetString("mudou-" + f.Name)
		}
		if r.Hash() == h {
			t.Errorf("FileRef.%s alterado não muda o hash", f.Name)
		}
	}
}

// TestFileRefLabelOptional: a FileRef without Label keeps the JSON of before
// the field existed (old requests and audit lines keep their hash), and with
// Label the label is in the JSON.
func TestFileRefLabelOptional(t *testing.T) {
	without, _ := json.Marshal(FileRef{Path: "/c/a/.env.enc", SHA256: "aa"})
	if string(without) != `{"path":"/c/a/.env.enc","sha256":"aa"}` {
		t.Fatalf("sem Label: %s", without)
	}
	with, _ := json.Marshal(FileRef{Path: "/c/a/.env.enc", SHA256: "aa", Tag: "qa", Label: "a · .env.enc"})
	if string(with) != `{"path":"/c/a/.env.enc","sha256":"aa","tag":"qa","label":"a · .env.enc"}` {
		t.Fatalf("com Label: %s", with)
	}
	a := &Request{Op: "export", Files: []FileRef{{Path: "/c/a/.env.enc", SHA256: "aa"}}}
	b := &Request{Op: "export", Files: []FileRef{{Path: "/c/a/.env.enc", SHA256: "aa", Label: "a · .env.enc"}}}
	if a.Hash() == b.Hash() {
		t.Fatal("Label não entra no hash")
	}
	// The order of the files is part of the request.
	c := &Request{Op: "export", Files: []FileRef{{Path: "/1"}, {Path: "/2"}}}
	d := &Request{Op: "export", Files: []FileRef{{Path: "/2"}, {Path: "/1"}}}
	if c.Hash() == d.Hash() {
		t.Fatal("ordem dos arquivos não entra no hash")
	}
}

// TestAuditFields: what goes to the audit log carries the request's hash and
// the fields of the page, and the optional keys only when set.
func TestAuditFields(t *testing.T) {
	r := fixedRequest()
	f := r.AuditFields()
	if f["request_hash"] != r.Hash() {
		t.Fatalf("request_hash = %v, quero %s", f["request_hash"], r.Hash())
	}
	for _, k := range []string{"op", "file", "file_sha256", "argv", "cwd", "project_root", "git_remote", "git_head",
		"git_dirty", "enc_uncommitted", "changed_vars", "origin_heuristic", "plain_env_present", "files", "vault", "twin",
		"by_default", "default_was", "project_name"} {
		if _, ok := f[k]; !ok {
			t.Errorf("AuditFields sem %q", k)
		}
	}
	if f["project_name"] != "Projeto Canário" || f["default_was"] != ".env.qa.enc" || f["by_default"] != true {
		t.Fatalf("campos opcionais: %v %v %v", f["project_name"], f["default_was"], f["by_default"])
	}

	plain := &Request{Op: "run", File: "/x/.env.enc"}
	g := plain.AuditFields()
	for _, k := range []string{"by_default", "default_was", "project_name"} {
		if _, ok := g[k]; ok {
			t.Errorf("AuditFields com %q vazio", k)
		}
	}
	if g["request_hash"] != plain.Hash() {
		t.Fatal("request_hash do pedido simples")
	}
}

// TestHashCoversSSH: every detail of an SSH request enters the hash (doc 06
// §41.5, T251): address, port, user, identity, key, command.
func TestHashCoversSSH(t *testing.T) {
	typ := reflect.TypeOf(SSH{})
	base := (&Request{SSH: &SSH{}}).Hash()
	for i := 0; i < typ.NumField(); i++ {
		s := &SSH{}
		reflect.ValueOf(s).Elem().Field(i).Set(nonZero(t, typ.Field(i).Type, "a"))
		if (&Request{SSH: s}).Hash() == base {
			t.Errorf("campo SSH.%s não muda o hash", typ.Field(i).Name)
		}
	}
}

// Access (doc 06 §58): only the keys the approval lets in or keeps are
// granted, never the ones that leave; and the audit records who.
func TestAccessGranted(t *testing.T) {
	var none *Access
	if none.Granted() != nil {
		t.Error("sem lista, alguém foi aprovado")
	}
	x := &Access{Add: []Holder{{"a", "k1"}}, Stay: []Holder{{"b", "k2"}}, Leave: []Holder{{"c", "k3"}}}
	if got := strings.Join(x.Granted(), " "); got != "k1 k2" {
		t.Errorf("aprovadas: %q", got)
	}
	if (&Request{}).AuditFields()["access"] != nil || (&Request{Access: x}).AuditFields()["access"] != x {
		t.Error("a auditoria não diz quem ganhou e perdeu o acesso")
	}
}
