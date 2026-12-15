// Command releasesign creates the release signing key and signs SHA256SUMS in
// the release workflow (doc 06 §10). It uses only the Go standard library.
//
//	go run ./cmd/releasesign genkey
//	ENVGUARD_RELEASE_SIGNING_KEY=... go run ./cmd/releasesign sign <versão> dist/SHA256SUMS > dist/SHA256SUMS.sig
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"strings"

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
		seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("ENVGUARD_RELEASE_SIGNING_KEY")))
		if err != nil || len(seed) != ed25519.SeedSize {
			return fmt.Errorf("ENVGUARD_RELEASE_SIGNING_KEY ausente ou inválida")
		}
		sums, err := os.ReadFile(args[2])
		if err != nil {
			return err
		}
		sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), update.SignedMessage(args[1], sums))
		fmt.Println(base64.StdEncoding.EncodeToString(sig))
		return nil
	}
	return fmt.Errorf("uso: releasesign genkey | releasesign sign <versão> <SHA256SUMS>")
}
