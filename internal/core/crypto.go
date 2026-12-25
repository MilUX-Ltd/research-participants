package core

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/argon2"
)

// Keys holds the sub-keys derived from the one master key. The master key is
// kept in its own file so that a copy of the database alone reveals no identity.
type Keys struct {
	aead          cipher.AEAD
	index, audit_ []byte
}

// LoadOrCreateKey reads the master key at path. A new key is made only when
// create is true, so an existing database is never paired with a fresh key.
func LoadOrCreateKey(path string, create bool) ([]byte, error) {
	raw, err := os.ReadFile(path)
	if err == nil {
		key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil || len(key) != 32 {
			return nil, fmt.Errorf("the key file %s is not a valid 32-byte key", path)
		}
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if !create {
		return nil, fmt.Errorf("the database exists but its key file %s is missing; restore the key from your backup", path)
	}
	key := make([]byte, 32)
	rand.Read(key)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if _, err := f.WriteString(base64.StdEncoding.EncodeToString(key) + "\n"); err != nil {
		return nil, err
	}
	return key, f.Sync()
}

func NewKeys(master []byte) (*Keys, error) {
	derive := func(info string) ([]byte, error) {
		return hkdf.Key(sha256.New, master, nil, "research-participants/v1/"+info, 32)
	}
	enc, err := derive("encrypt")
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(enc)
	if err != nil {
		return nil, err
	}
	k := &Keys{}
	if k.aead, err = cipher.NewGCM(block); err != nil {
		return nil, err
	}
	if k.index, err = derive("index"); err != nil {
		return nil, err
	}
	k.audit_, err = derive("audit")
	return k, err
}

// Seal encrypts plain, binding it to context (for example "participant:12") so
// that a ciphertext moved to another record will not open.
func (k *Keys) Seal(context, plain string) []byte {
	nonce := make([]byte, k.aead.NonceSize())
	rand.Read(nonce)
	return k.aead.Seal(nonce, nonce, []byte(plain), []byte(context))
}

func (k *Keys) Open(context string, sealed []byte) (string, error) {
	if len(sealed) == 0 {
		return "", nil
	}
	n := k.aead.NonceSize()
	if len(sealed) < n {
		return "", errors.New("sealed value is too short")
	}
	plain, err := k.aead.Open(nil, sealed[:n], sealed[n:], []byte(context))
	if err != nil {
		return "", errors.New("could not decrypt a record: wrong key, or the data was altered")
	}
	return string(plain), nil
}

// EmailIndex is a keyed hash that finds duplicates without storing the address.
func (k *Keys) EmailIndex(email string) string {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return ""
	}
	return hex.EncodeToString(mac(k.index, email))
}

func mac(key []byte, s string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(s))
	return h.Sum(nil)
}

// NewToken returns a URL-safe secret with 256 bits of randomness.
func NewToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashToken is how secrets are stored. They are random, so a plain hash is enough.
func HashToken(t string) string {
	s := sha256.Sum256([]byte(t))
	return hex.EncodeToString(s[:])
}

const (
	argonTime   = 2
	argonMemory = 19 * 1024 // KiB; the OWASP minimum for Argon2id with t=2, p=1
)

func HashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	h := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, 1, 32)
	return hex.EncodeToString(salt) + "$" + hex.EncodeToString(h)
}

func CheckPassword(stored, pw string) bool {
	s, h, ok := strings.Cut(stored, "$")
	if !ok {
		return false
	}
	salt, err1 := hex.DecodeString(s)
	want, err2 := hex.DecodeString(h)
	if err1 != nil || err2 != nil {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, argonTime, argonMemory, 1, 32)
	return subtle.ConstantTimeCompare(got, want) == 1
}
