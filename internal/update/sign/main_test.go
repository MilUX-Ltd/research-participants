package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/milux-ltd/research-participants/internal/update"
)

// A release signed with a key the app does not trust must stop before it is
// published, and nothing it prints may show the key.
func TestWrongKeyStopsTheRelease(t *testing.T) {
	if key, err := update.Key(); err != nil || len(key) != ed25519.PublicKeySize {
		t.Fatalf("the app's public key does not read: %v", err)
	}
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKey(other, "")
	if err != nil {
		t.Fatal(err)
	}
	secret := string(pem.EncodeToMemory(block))
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, update.FileFor("1.2.3")), []byte("app"), 0o600)
	for name, x := range map[string]struct{ secret, says string }{
		"another key": {secret, "does not match"},
		"half a key":  {secret[:len(secret)/2], "is not an ed25519 private key"},
		"no key":      {"", "is not set"},
	} {
		err := sign("1.2.3", dir, x.secret)
		if err == nil || !strings.Contains(err.Error(), x.says) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, update.NoteFile)); err == nil {
		t.Error("it signed something")
	}
}
