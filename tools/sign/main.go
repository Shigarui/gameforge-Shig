// Command sign signs a release's SHA256SUMS.txt with the project's Ed25519
// key, for the app's self-update (internal/update checks the signature
// with the public key it contains).
//
//	go run ./tools/sign -genkey               # once: make the key pair
//	go run ./tools/sign SHA256SUMS.txt        # writes SHA256SUMS.txt.sig
//
// The private key stays in the release maintainer's home folder, never in
// the repository or the packages.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	home, _ := os.UserHomeDir()
	keyPath := flag.String("key", filepath.Join(home, ".romsmith-release", "signing.key"), "private key file")
	genkey := flag.Bool("genkey", false, "make a new key pair (refuses to replace an existing key)")
	flag.Parse()
	if err := run(*keyPath, *genkey, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "sign:", err)
		os.Exit(1)
	}
}

func run(keyPath string, genkey bool, files []string) error {
	if genkey {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(keyPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		if _, err := f.WriteString(base64.StdEncoding.EncodeToString(priv.Seed()) + "\n"); err != nil {
			f.Close()
			return err
		}
		if err := f.Close(); err != nil {
			return err
		}
		fmt.Println("public key:", base64.StdEncoding.EncodeToString(pub))
		return nil
	}
	if len(files) == 0 {
		return fmt.Errorf("no file to sign")
	}
	b, err := os.ReadFile(keyPath)
	if err != nil {
		return err
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(b)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return fmt.Errorf("%s: not a key", keyPath)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	for _, name := range files {
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		sig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, data))
		if err := os.WriteFile(name+".sig", []byte(sig+"\n"), 0o644); err != nil {
			return err
		}
		fmt.Println("signed", name, "with public key", base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey)))
	}
	return nil
}
