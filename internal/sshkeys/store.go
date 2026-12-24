// Package sshkeys keeps the SSH keys and servers of the vault and connects
// with them after an approval (doc 06 §41). The private key is encrypted in
// the vault and never leaves this process: the system's ssh gets signatures
// from an agent that lives only for one approved login.
package sshkeys

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/americofreitasjr/envguard/internal/registry"
	"golang.org/x/crypto/ssh"
)

// File is the list of keys and servers in the vault; Dir, the folder of the
// encrypted private keys.
const (
	File = "ssh.json"
	Dir  = "ssh"
)

// Version of the file format.
const Version = 1

// Store is ssh.json: names and public data only.
type Store struct {
	Version int                `json:"versao"`
	Keys    map[string]*Key    `json:"chaves"`
	Servers map[string]*Server `json:"servidores"`
}

// Signature is one computer's signature of an item, by its age recipient.
type Signature struct {
	Key string `json:"chave"` // Ed25519 public key, base64
	Sig string `json:"assinatura"`
}

// Key is one SSH key: the private part is in ssh/<id>.env.enc.
type Key struct {
	Name    string               `json:"nome"`
	Public  string               `json:"publica"`           // "ssh-ed25519 AAAA…"
	Brought bool                 `json:"trazida,omitempty"` // it already lived in a file
	Created string               `json:"criada,omitempty"`  // AAAA-MM-DD
	Sigs    map[string]Signature `json:"assinaturas"`
}

// Server is one server a key connects to.
type Server struct {
	Name    string               `json:"nome"`
	Addr    string               `json:"endereco"`
	Port    int                  `json:"porta"`
	User    string               `json:"usuario"`
	Key     string               `json:"chave"`         // key id
	HostKey string               `json:"identificacao"` // the server's own public key
	Sigs    map[string]Signature `json:"assinaturas"`
}

// NewStore is an empty store.
func NewStore() *Store {
	return &Store{Version: Version, Keys: map[string]*Key{}, Servers: map[string]*Server{}}
}

// Load reads ssh.json of the vault; a vault without it has an empty store.
func Load(vaultDir string) (*Store, error) {
	data, err := os.ReadFile(filepath.Join(vaultDir, File))
	if os.IsNotExist(err) {
		return NewStore(), nil
	}
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

// Parse reads ssh.json.
func Parse(data []byte) (*Store, error) {
	s := NewStore()
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("%s do cofre está corrompido: %v", File, err)
	}
	if s.Version > Version {
		return nil, fmt.Errorf("%s do cofre é de uma versão mais nova do EnvGuard; atualize este computador", File)
	}
	if s.Keys == nil {
		s.Keys = map[string]*Key{}
	}
	if s.Servers == nil {
		s.Servers = map[string]*Server{}
	}
	for id, k := range s.Keys {
		if k == nil || !ValidID(id) {
			delete(s.Keys, id)
		}
	}
	for id, v := range s.Servers {
		if v == nil || !ValidID(id) {
			delete(s.Servers, id)
		}
	}
	return s, nil
}

// Marshal is the content of ssh.json.
func (s *Store) Marshal() ([]byte, error) {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// ValidID accepts only the ids this package makes: they name files.
func ValidID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// EncFile is the encrypted private key of id, relative to the vault.
func EncFile(id string) string { return Dir + "/" + id + ".env.enc" }

// InDir reports whether rel (slashes, relative to the vault) is an SSH key.
func InDir(rel string) bool { return strings.HasPrefix(rel, Dir+"/") }

func keyMessage(id string, k *Key) []byte {
	c := *k
	c.Sigs = nil
	data, _ := json.Marshal(c)
	return append([]byte("envguard-ssh-chave-v1\n"+id+"\n"), data...)
}

func serverMessage(id string, v *Server) []byte {
	c := *v
	c.Sigs = nil
	data, _ := json.Marshal(c)
	return append([]byte("envguard-ssh-servidor-v1\n"+id+"\n"), data...)
}

func signItem(s registry.Signer, msg []byte) Signature {
	return Signature{
		Key: base64.StdEncoding.EncodeToString(s.Key.Public().(ed25519.PublicKey)),
		Sig: base64.StdEncoding.EncodeToString(ed25519.Sign(s.Key, msg)),
	}
}

// SignKey signs a key written by this computer: the signatures of the
// others were of what it was before.
func (s *Store) SignKey(id string, by registry.Signer) {
	k := s.Keys[id]
	k.Sigs = map[string]Signature{by.Recipient: signItem(by, keyMessage(id, k))}
}

// SignServer is SignKey of a server.
func (s *Store) SignServer(id string, by registry.Signer) {
	v := s.Servers[id]
	v.Sigs = map[string]Signature{by.Recipient: signItem(by, serverMessage(id, v))}
}

// AdoptServer adds this computer's signature, after an approval here, to a
// server (and its key) recorded by another one. It reports a change.
func (s *Store) AdoptServer(id string, by registry.Signer) bool {
	v := s.Servers[id]
	if v == nil {
		return false
	}
	changed := false
	if t, _ := s.ServerTrust(id, by); t == Foreign {
		v.Sigs[by.Recipient] = signItem(by, serverMessage(id, v))
		changed = true
	}
	if t, _ := s.KeyTrust(v.Key, by); t == Foreign {
		k := s.Keys[v.Key]
		k.Sigs[by.Recipient] = signItem(by, keyMessage(v.Key, k))
		changed = true
	}
	return changed
}

// Move hands the signatures of this computer from one age key to another
// (doc 06 §46.1); only the valid ones. It reports a change.
func (s *Store) Move(from, to registry.Signer) bool {
	changed := false
	move := func(sigs map[string]Signature, msg []byte) {
		if t, _ := trust(sigs, msg, from); t == Own {
			delete(sigs, from.Recipient)
			sigs[to.Recipient] = signItem(to, msg)
			changed = true
		}
	}
	for id, k := range s.Keys {
		move(k.Sigs, keyMessage(id, k))
	}
	for id, v := range s.Servers {
		move(v.Sigs, serverMessage(id, v))
	}
	return changed
}

// Trust is what the signatures of an item say on this computer.
type Trust int

const (
	// Untrusted: no valid signature. It never connects (R45).
	Untrusted Trust = iota
	// Foreign: recorded by another computer and not yet approved here.
	Foreign
	// Own: this computer signed exactly this content.
	Own
)

// ErrUntrusted is an item changed outside EnvGuard.
var ErrUntrusted = errors.New("os dados foram alterados fora do EnvGuard")

func trust(sigs map[string]Signature, msg []byte, me registry.Signer) (Trust, string) {
	if g, ok := sigs[me.Recipient]; ok && verify(me.Key.Public().(ed25519.PublicKey), msg, g.Sig) {
		return Own, me.Recipient
	}
	var by []string
	for r, g := range sigs {
		if r == me.Recipient {
			continue // this computer's signature counts only with its own key
		}
		pub, err := base64.StdEncoding.DecodeString(g.Key)
		if err == nil && len(pub) == ed25519.PublicKeySize && verify(pub, msg, g.Sig) {
			by = append(by, r)
		}
	}
	if len(by) == 0 {
		return Untrusted, ""
	}
	sort.Strings(by)
	return Foreign, by[0]
}

func verify(pub ed25519.PublicKey, msg []byte, sig string) bool {
	b, err := base64.StdEncoding.DecodeString(sig)
	return err == nil && ed25519.Verify(pub, msg, b)
}

// KeyTrust says who vouches for a key: the trust and that computer.
func (s *Store) KeyTrust(id string, me registry.Signer) (Trust, string) {
	k := s.Keys[id]
	if k == nil {
		return Untrusted, ""
	}
	return trust(k.Sigs, keyMessage(id, k), me)
}

// ServerTrust is KeyTrust of a server.
func (s *Store) ServerTrust(id string, me registry.Signer) (Trust, string) {
	v := s.Servers[id]
	if v == nil {
		return Untrusted, ""
	}
	return trust(v.Sigs, serverMessage(id, v), me)
}

// KeyIDs lists the keys by name.
func (s *Store) KeyIDs() []string {
	ids := make([]string, 0, len(s.Keys))
	for id := range s.Keys {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := strings.ToLower(s.Keys[ids[i]].Name), strings.ToLower(s.Keys[ids[j]].Name)
		if a != b {
			return a < b
		}
		return ids[i] < ids[j]
	})
	return ids
}

// ServerIDs lists the servers of a key by name; every server with key "".
func (s *Store) ServerIDs(key string) []string {
	var ids []string
	for id, v := range s.Servers {
		if key == "" || v.Key == key {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := strings.ToLower(s.Servers[ids[i]].Name), strings.ToLower(s.Servers[ids[j]].Name)
		if a != b {
			return a < b
		}
		return ids[i] < ids[j]
	})
	return ids
}

// FindServer is the server of that name; two servers with the same name (made
// on two computers at once) are an error, never a guess.
func (s *Store) FindServer(name string) (string, error) {
	found := ""
	for id, v := range s.Servers {
		if strings.EqualFold(v.Name, name) {
			if found != "" {
				return "", fmt.Errorf("há dois servidores com o nome %s; mude o nome de um deles em Segredos → Chaves SSH", name)
			}
			found = id
		}
	}
	return found, nil
}

// KeyByPublic is the id of the key with this public part, or "".
func (s *Store) KeyByPublic(pub ssh.PublicKey) string {
	want := PublicLine(pub)
	for _, id := range s.KeyIDs() {
		if s.Keys[id].Public == want {
			return id
		}
	}
	return ""
}

var (
	serverNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,62}$`)
	addrRE       = regexp.MustCompile(`^[A-Za-z0-9:][A-Za-z0-9._:-]{0,254}$`)
	userRE       = regexp.MustCompile(`^[A-Za-z0-9_.][A-Za-z0-9_.@-]{0,63}$`)
)

// CheckServer validates what the person typed. The name goes in a command
// line and the others in the arguments of ssh: none may look like an option.
func CheckServer(v *Server) error {
	switch {
	case !serverNameRE.MatchString(v.Name):
		return errors.New("o nome do servidor aceita letras sem acento, números, ponto, hífen e sublinhado, sem espaços")
	case !addrRE.MatchString(v.Addr):
		return errors.New("endereço inválido: informe o nome ou o IP do servidor, sem usuário nem porta")
	case v.Port < 1 || v.Port > 65535:
		return errors.New("a porta vai de 1 a 65535 (o normal é 22)")
	case !userRE.MatchString(v.User):
		return errors.New("usuário inválido: informe o nome da conta no servidor")
	}
	return nil
}
