// Package sshkeys keeps the SSH keys and servers of the vault and connects
// with them after an approval (doc 06 §41). The private key is encrypted in
// the vault and never leaves this process: the system's ssh gets signatures
// from an agent that lives only for one approved login.
package sshkeys

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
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

// Version is the newest format this program reads: 2 has servers with
// options (doc 06 §63) and 3, a key change in progress, the keys that still
// enter and servers without a key (§69.8). The versions before would ignore
// them, so each number is written only when something needs it.
const Version = 3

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
	Name    string `json:"nome"`
	Addr    string `json:"endereco"`
	Port    int    `json:"porta"`
	User    string `json:"usuario"`
	Key     string `json:"chave"`         // key id; "" without a key (§69.3)
	HostKey string `json:"identificacao"` // the server's own public key
	Options
	// Next is the key of a change in progress: it becomes Key only after it
	// enters (§69.3). Still are the other keys known to enter the server.
	Next  string               `json:"nova,omitempty"`
	Still []Enter              `json:"ainda_entram,omitempty"`
	Sigs  map[string]Signature `json:"assinaturas"`
}

// Enter is a key that enters a server: from the vault, from a file or already
// gone, so it goes by its public part.
type Enter struct {
	Name   string `json:"nome"`
	Public string `json:"publica"`
}

// Enters reports whether the key is known to enter besides the server's own.
func (v *Server) Enters(public string) bool {
	for _, e := range v.Still {
		if e.Public == public {
			return true
		}
	}
	return false
}

// AddStill remembers a key that enters; DropStill forgets one.
func (v *Server) AddStill(name, public string) {
	if public != "" && !v.Enters(public) {
		v.Still = append(v.Still[:len(v.Still):len(v.Still)], Enter{Name: name, Public: public})
	}
}

func (v *Server) DropStill(public string) {
	var out []Enter
	for _, e := range v.Still {
		if e.Public != public {
			out = append(out, e)
		}
	}
	v.Still = out
}

// Options are how to reach a server and what opens with it (doc 06 §63).
// They are inside the signature of the server.
type Options struct {
	Via      string    `json:"por,omitempty"`    // server id: ProxyJump
	Forwards []Forward `json:"portas,omitempty"` // LocalForward
	Socks    int       `json:"proxy,omitempty"`  // DynamicForward: a local port
	Alive    int       `json:"ativa,omitempty"`  // ServerAliveInterval, in seconds
}

// None reports whether nothing was chosen.
func (o Options) None() bool {
	return o.Via == "" && len(o.Forwards) == 0 && o.Socks == 0 && o.Alive == 0
}

// Tunnels reports whether a port opens on this computer.
func (o Options) Tunnels() bool { return len(o.Forwards) > 0 || o.Socks != 0 }

// Forward brings a port seen by the server to 127.0.0.1:Local.
type Forward struct {
	Local int    `json:"local"`
	Host  string `json:"endereco"`
	Port  int    `json:"porta"`
}

// Dest is "10.0.0.8:5432".
func (f Forward) Dest() string { return net.JoinHostPort(f.Host, strconv.Itoa(f.Port)) }

// ParseForward reads the two fields of the form: the local port and
// "address:port".
func ParseForward(local, dest string) (Forward, error) {
	var f Forward
	n, err := strconv.Atoi(local)
	if err != nil || n < 1 || n > 65535 {
		return f, errors.New("a porta neste computador vai de 1 a 65535")
	}
	host, port, err := net.SplitHostPort(dest)
	p, perr := strconv.Atoi(port)
	if err != nil || perr != nil || !addrRE.MatchString(host) || p < 1 || p > 65535 {
		return f, errors.New("informe o endereço e a porta vistos do servidor, como 10.0.0.8:5432")
	}
	return Forward{Local: n, Host: host, Port: p}, nil
}

const (
	maxForwards = 10
	// MaxVia is how many servers a connection may go through.
	MaxVia = 3
)

func checkOptions(o Options) error {
	if o.Via != "" && !ValidID(o.Via) {
		return errors.New("escolha na lista o servidor por onde passar")
	}
	if len(o.Forwards) > maxForwards {
		return fmt.Errorf("um servidor traz até %d portas", maxForwards)
	}
	used := map[int]bool{}
	for _, f := range o.Forwards {
		if _, err := ParseForward(strconv.Itoa(f.Local), f.Dest()); err != nil {
			return err
		}
		if used[f.Local] {
			return fmt.Errorf("a porta %d deste computador aparece duas vezes", f.Local)
		}
		used[f.Local] = true
	}
	switch {
	case o.Socks < 0 || o.Socks > 65535:
		return errors.New("a porta do proxy vai de 1 a 65535")
	case o.Socks != 0 && used[o.Socks]:
		return fmt.Errorf("a porta %d deste computador aparece duas vezes", o.Socks)
	case o.Alive < 0 || o.Alive > 3600:
		return errors.New("o intervalo para manter a conexão ativa vai de 1 a 3600 segundos")
	}
	return nil
}

// Same reports whether two servers are the same record, whoever signed it.
func (v *Server) Same(o *Server) bool {
	return bytes.Equal(serverMessage("", v), serverMessage("", o))
}

// Route lists the servers to go through to reach id, the first one first and
// without id. A circle, a missing server and a long path are errors.
func (s *Store) Route(id string) ([]string, error) {
	var out []string
	seen := map[string]bool{id: true}
	for v := s.Servers[id]; v != nil && v.Via != ""; {
		next := s.Servers[v.Via]
		switch {
		case next == nil:
			return nil, fmt.Errorf("o servidor por onde %s passa não está mais na lista; edite %s e escolha outro", v.Name, v.Name)
		case seen[v.Via]:
			return nil, fmt.Errorf("o caminho de %s passa duas vezes por %s; escolha outro servidor", s.Servers[id].Name, next.Name)
		case len(out) == MaxVia:
			return nil, fmt.Errorf("o caminho de %s passa por mais de %d servidores", s.Servers[id].Name, MaxVia)
		}
		seen[v.Via] = true
		out = append([]string{v.Via}, out...)
		v = next
	}
	return out, nil
}

// Through are the servers whose path goes directly through id.
func (s *Store) Through(id string) []string {
	var out []string
	for _, x := range s.ServerIDs("") {
		if s.Servers[x].Via == id {
			out = append(out, x)
		}
	}
	return out
}

// NewStore is an empty store.
func NewStore() *Store {
	return &Store{Version: 1, Keys: map[string]*Key{}, Servers: map[string]*Server{}}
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
	for _, v := range s.Servers {
		switch {
		case v.Next != "" || len(v.Still) > 0 || v.Key == "":
			s.Version = max(s.Version, 3)
		case !v.Options.None():
			s.Version = max(s.Version, 2)
		}
	}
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

// Uses are the servers of a key by name, also the ones changing to it.
func (s *Store) Uses(key string) []string {
	var ids []string
	for _, id := range s.ServerIDs("") {
		if v := s.Servers[id]; key != "" && (v.Key == key || v.Next == key) {
			ids = append(ids, id)
		}
	}
	return ids
}

// SameTarget is the server already recorded with the same address, port, user
// and way as v, but the server except; "" without one (§69.7).
func (s *Store) SameTarget(v *Server, except string) string {
	for _, id := range s.ServerIDs("") {
		if o := s.Servers[id]; id != except && strings.EqualFold(o.Addr, v.Addr) && o.Port == v.Port && o.User == v.User && o.Via == v.Via {
			return id
		}
	}
	return ""
}

// KeyOf is the id of the key with this public line, or "".
func (s *Store) KeyOf(public string) string {
	for _, id := range s.KeyIDs() {
		if s.Keys[id].Public == public {
			return id
		}
	}
	return ""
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
	return s.KeyOf(PublicLine(pub))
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
	return checkOptions(v.Options)
}
