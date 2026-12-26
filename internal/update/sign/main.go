// Command sign writes the signed note that tells Mac apps about a new version.
// The release workflow runs it, with the private key in UPDATE_SIGNING_KEY:
//
//	go run ./internal/update/sign 1.2.3 dist/release
//
// It refuses a key that does not match the one the app trusts, because a release
// signed with any other would leave every installed copy unable to update.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/crypto/ssh"

	"github.com/milux-ltd/research-participants/internal/update"
)

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "sign: give a version and the folder that holds its files")
		os.Exit(2)
	}
	if err := sign(os.Args[1], os.Args[2], os.Getenv("UPDATE_SIGNING_KEY")); err != nil {
		fmt.Fprintln(os.Stderr, "sign:", err)
		os.Exit(1)
	}
}

func sign(version, dir, secret string) error {
	trusted, err := update.Key()
	if err != nil {
		return err
	}
	if trusted == nil {
		return errors.New("the app has no public key yet; see docs/releasing.md")
	}
	if secret == "" {
		return errors.New("UPDATE_SIGNING_KEY is not set; see docs/releasing.md")
	}
	// Errors from here on must never quote the key.
	parsed, err := ssh.ParseRawPrivateKey([]byte(secret))
	key, ok := parsed.(*ed25519.PrivateKey)
	if err != nil || !ok {
		return errors.New("UPDATE_SIGNING_KEY is not an ed25519 private key without a passphrase")
	}
	if !trusted.Equal(key.Public()) {
		return errors.New("UPDATE_SIGNING_KEY does not match the public key in the app")
	}
	body, err := os.ReadFile(filepath.Join(dir, update.FileFor(version)))
	if err != nil {
		return err
	}
	note, err := json.Marshal(update.Note{For: "mac", Version: version, File: update.FileFor(version), SHA256: fmt.Sprintf("%x", sha256.Sum256(body)), Size: int64(len(body))})
	if err != nil {
		return err
	}
	sig := []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(*key, note)))
	if _, err := update.Open(trusted, note, sig); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, update.NoteFile), note, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, update.SigFile), sig, 0o644)
}
