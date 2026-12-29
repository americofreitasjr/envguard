package vault

import (
	"encoding/json"
	"testing"
)

// T253 (vault): ssh.json from two computers merges by key and by server; an
// item changed on both sides stays whole as this computer has it, never made
// of two versions that nobody signed.
func TestT253MergeSSH(t *testing.T) {
	base := `{"versao":1,"chaves":{"a":{"nome":"A"},"x":{"nome":"X"}},"servidores":{"s":{"nome":"s","porta":22}}}`
	ours := `{"versao":1,"chaves":{"a":{"nome":"A"},"b":{"nome":"B"},"x":{"nome":"X"}},"servidores":{"s":{"nome":"s","porta":23}}}`
	theirs := `{"versao":1,"chaves":{"a":{"nome":"A2"},"c":{"nome":"C"}},"servidores":{"s":{"nome":"t","porta":22}}}`
	var got struct {
		Versao     int
		Chaves     map[string]struct{ Nome string }
		Servidores map[string]struct {
			Nome  string
			Porta int
		}
	}
	if err := json.Unmarshal(mergeSSH([]byte(base), []byte(ours), []byte(theirs)), &got); err != nil {
		t.Fatal(err)
	}
	if got.Versao != 1 || len(got.Chaves) != 3 || got.Chaves["a"].Nome != "A2" || got.Chaves["b"].Nome != "B" || got.Chaves["c"].Nome != "C" {
		t.Fatalf("chaves: %+v", got.Chaves)
	}
	if s := got.Servidores["s"]; s.Nome != "s" || s.Porta != 23 {
		t.Fatalf("servidor mudado dos dois lados: %+v", s)
	}
	if string(mergeSSH(nil, nil, []byte(theirs))) != theirs || string(mergeSSH([]byte(base), []byte(ours), nil)) != ours {
		t.Fatal("um lado vazio")
	}
	if !isVaultTree([]string{SSHFile, "ssh/k1.env.enc", "projetos.json"}) {
		t.Fatal("um cofre com chaves SSH deixou de ser reconhecido")
	}
}

// T403 (doc 06 §63.4): the union keeps the newer format, whichever side has
// it, so that an older program does not connect ignoring the path.
func TestT403MergeSSHVersion(t *testing.T) {
	v1, v2 := `{"versao":1,"chaves":{},"servidores":{}}`, `{"versao":2,"chaves":{},"servidores":{"a":{"por":"b"}}}`
	for _, c := range [][3]string{{v1, v1, v2}, {v1, v2, v1}} {
		var got struct {
			Version int                        `json:"versao"`
			Servers map[string]json.RawMessage `json:"servidores"`
		}
		if err := json.Unmarshal(mergeSSH([]byte(c[0]), []byte(c[1]), []byte(c[2])), &got); err != nil || got.Version != 2 || len(got.Servers) != 1 {
			t.Errorf("%v: %+v", err, got)
		}
	}
}
