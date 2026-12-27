// Command releasesign creates the release signing key and signs SHA256SUMS in
// the release workflow (doc 06 §10) and the page of the phone in the workflow
// of the pages (doc 06 §52).
//
//	go run ./cmd/releasesign genkey
//	ENVGUARD_RELEASE_SIGNING_KEY=... go run ./cmd/releasesign sign <versão> dist/SHA256SUMS > dist/SHA256SUMS.sig
//	ENVGUARD_RELEASE_SIGNING_KEY=... go run ./cmd/releasesign pagina <pasta publicada>
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/americofreitasjr/envguard/internal/phone"
	"github.com/americofreitasjr/envguard/internal/update"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 1 && args[0] == "genkey":
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		fmt.Println("Pública (variável ENVGUARD_RELEASE_PUBLIC_KEY do repositório):")
		fmt.Println(base64.StdEncoding.EncodeToString(pub))
		fmt.Println("Privada (secret ENVGUARD_RELEASE_SIGNING_KEY; não guarde em outro lugar sem proteção):")
		fmt.Println(base64.StdEncoding.EncodeToString(priv.Seed()))
		return nil
	case len(args) == 3 && args[0] == "sign":
		key, err := signingKey()
		if err != nil {
			return err
		}
		sums, err := os.ReadFile(args[2])
		if err != nil {
			return err
		}
		sig := ed25519.Sign(key, update.SignedMessage(args[1], sums))
		fmt.Println(base64.StdEncoding.EncodeToString(sig))
		return nil
	case len(args) == 2 && args[0] == "pagina":
		key, err := signingKey()
		if err != nil {
			return err
		}
		list := phone.PageManifest(phone.PageNumber, phone.PageFiles())
		sig := base64.StdEncoding.EncodeToString(ed25519.Sign(key, list)) + "\n"
		if err := os.WriteFile(filepath.Join(args[1], "pagina.txt"), list, 0o644); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(args[1], "pagina.txt.sig"), []byte(sig), 0o644)
	}
	return fmt.Errorf("uso: releasesign genkey | releasesign sign <versão> <SHA256SUMS> | releasesign pagina <pasta>")
}

// signingKey is the release key of the environment. With the public key of
// the programs also there, a key that is not its pair is refused: the
// signature would serve nobody.
func signingKey() (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("ENVGUARD_RELEASE_SIGNING_KEY")))
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("ENVGUARD_RELEASE_SIGNING_KEY ausente ou inválida")
	}
	key := ed25519.NewKeyFromSeed(seed)
	pub := strings.TrimSpace(os.Getenv("ENVGUARD_RELEASE_PUBLIC_KEY"))
	if pub != "" && pub != base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)) {
		return nil, fmt.Errorf("ENVGUARD_RELEASE_SIGNING_KEY não é o par de ENVGUARD_RELEASE_PUBLIC_KEY")
	}
	return key, nil
}
