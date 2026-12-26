package main

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Identity is this computer's own proof of who it is. It never leaves the computer.
type Identity struct {
	Cert, CertKey []byte // for the office link
	Drive         []byte // X25519, for the drive link
}

// Computer is one colleague's computer, as the lead's app knows it.
type Computer struct {
	ID      string // random, and the name of its folder on a drive
	Name    string
	Office  string // fingerprint of its certificate
	Drive   []byte // its public key
	Check   string // shown on both screens until it is let in
	Let     bool   // the lead has compared the check number and let it in
	Added   time.Time
	Expires time.Time // when a computer that has not been let in is forgotten
}

// Invite is a join code that has not been used yet.
type Invite struct {
	ID, Name string
	Secret   []byte
	Expires  time.Time
}

// Joined is what a colleague's computer knows about the lead's.
type Joined struct {
	Code   Code
	Folder string // the drive as this computer sees it
	ID     string
}

type State struct {
	Me        Identity
	Route     string // "office" or "drive", on the lead's computer
	Folder    string
	Computers []Computer
	Invites   []Invite
	Joined    *Joined
}

// Store keeps the state in one private file.
type Store struct {
	mu   sync.Mutex
	path string
	s    State
}

func openStore(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	st := &Store{path: filepath.Join(dir, "team-link.json")}
	b, err := os.ReadFile(st.path)
	if err == nil {
		if err = json.Unmarshal(b, &st.s); err != nil {
			return nil, fmt.Errorf("%s cannot be read: %w", st.path, err)
		}
		return st, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if st.s.Me, err = newIdentity(); err != nil {
		return nil, err
	}
	return st, st.change(func(*State) error { return nil })
}

func (st *Store) get() State {
	st.mu.Lock()
	defer st.mu.Unlock()
	s := st.s
	s.Computers = append([]Computer(nil), s.Computers...)
	s.Invites = append([]Invite(nil), s.Invites...)
	return s
}

// change saves what fn did, or keeps nothing if it or the save fails.
func (st *Store) change(fn func(*State) error) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	next := st.s
	next.Computers = append([]Computer(nil), st.s.Computers...)
	next.Invites = append([]Invite(nil), st.s.Invites...)
	if err := fn(&next); err != nil {
		return err
	}
	b, err := json.MarshalIndent(next, "", " ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(st.path+".new", b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(st.path+".new", st.path); err != nil {
		return err
	}
	st.s = next
	return nil
}

func newIdentity() (Identity, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Identity{}, err
	}
	n, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return Identity{}, err
	}
	t := &x509.Certificate{SerialNumber: n, Subject: pkix.Name{CommonName: "Team Link"},
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().AddDate(10, 0, 0)}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &k.PublicKey, k)
	if err != nil {
		return Identity{}, err
	}
	raw, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return Identity{}, err
	}
	d, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return Identity{}, err
	}
	return Identity{Cert: der, CertKey: raw, Drive: d.Bytes()}, nil
}

func (i Identity) tls() (tls.Certificate, error) {
	k, err := x509.ParsePKCS8PrivateKey(i.CertKey)
	return tls.Certificate{Certificate: [][]byte{i.Cert}, PrivateKey: k}, err
}

func (i Identity) drivePublic() []byte {
	k, err := ecdh.X25519().NewPrivateKey(i.Drive)
	if err != nil {
		return nil
	}
	return k.PublicKey().Bytes()
}

func fingerprint(cert []byte) string {
	s := sha256.Sum256(cert)
	return hex.EncodeToString(s[:])
}

// checkNumber is shown on both screens while a computer waits to be let in. A
// different computer that used the code first would show a different number.
func checkNumber(secret []byte, office string, drive []byte) string {
	h := sha256.New()
	h.Write([]byte("team-link/check/"))
	h.Write(secret)
	h.Write([]byte(office))
	h.Write(drive)
	n := binary.BigEndian.Uint64(h.Sum(nil)) % 1_000_000
	return fmt.Sprintf("%03d %03d", n/1000, n%1000)
}

// Code is what a join code carries. It proves which computer is the lead's, and
// lets one computer ask to join.
type Code struct {
	V      int      `json:"v"`
	Route  string   `json:"r"`
	At     []string `json:"a,omitempty"` // where to find the lead's computer
	Office string   `json:"o,omitempty"`
	Drive  []byte   `json:"d,omitempty"`
	ID     string   `json:"i"`
	Secret []byte   `json:"s"`
}

func (c Code) String() string {
	b, _ := json.Marshal(c)
	return "TL1-" + base64.RawURLEncoding.EncodeToString(b)
}

func readCode(s string) (Code, error) {
	var c Code
	bad := errors.New("That is not a whole join code. Copy it again, from TL1 to the end.")
	s, ok := strings.CutPrefix(strings.Join(strings.Fields(s), ""), "TL1-")
	if !ok {
		return c, bad
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(b, &c) != nil || c.V != 1 || !isID(c.ID) || len(c.Secret) != 32 {
		return c, bad
	}
	if c.Route == "office" && len(c.At) > 0 && len(c.Office) == 64 || c.Route == "drive" && len(c.Drive) == 32 {
		return c, nil
	}
	return c, bad
}

func newID() string { return hex.EncodeToString(random(16)) }

func isID(s string) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == 16 && strings.ToLower(s) == s
}

func random(n int) []byte {
	b := make([]byte, n)
	rand.Read(b)
	return b
}
