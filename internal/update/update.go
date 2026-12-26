// Package update finds, checks and unpacks new versions of the Mac app. It holds
// no rules about who may ask: package core decides that, and whether to ask at all.
//
// Each release carries a short note that names the new version and the hash of its
// file. The note is signed with the project's key, whose public half is below.
package update

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// These are variables so that tests can build a program that trusts another key
// and looks somewhere else. Nothing changes them while the program runs.
var (
	publicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIK5lO+4ayu4MOWV4DoLaBqpk7ReWgVTDgvSStxKW1mXs research-participants updates"
	releases  = "https://github.com/MilUX-Ltd/research-participants/releases"
)

const (
	AppName  = "Research Participants.app"
	NoteFile = "update-mac.json"
	SigFile  = NoteFile + ".sig"

	mostNote = 64 << 10
	mostApp  = 1 << 30
)

// Problem is something that went wrong, in words for the person at the screen.
type Problem string

func (p Problem) Error() string { return string(p) }

// Note describes one release.
type Note struct {
	For     string `json:"for"`
	Version string `json:"version"`
	File    string `json:"file"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
}

// Key reads the public key that this program trusts. It is empty in a build that
// cannot update itself.
func Key() (ed25519.PublicKey, error) {
	if publicKey == "" {
		return nil, nil
	}
	const prefix = "\x00\x00\x00\x0bssh-ed25519\x00\x00\x00\x20"
	f := strings.Fields(publicKey)
	if len(f) >= 2 && f[0] == "ssh-ed25519" {
		if b, err := base64.StdEncoding.DecodeString(f[1]); err == nil && len(b) == len(prefix)+ed25519.PublicKeySize && strings.HasPrefix(string(b), prefix) {
			return b[len(prefix):], nil
		}
	}
	return nil, errors.New("the public key for updates is damaged")
}

var versionForm = regexp.MustCompile(`^\d{1,6}\.\d{1,6}\.\d{1,6}$`)

// Newer says whether version a comes after b. Anything that is not three plain
// numbers is never newer, and nothing is newer than it.
func Newer(a, b string) bool {
	if !versionForm.MatchString(a) || !versionForm.MatchString(b) {
		return false
	}
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range x {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if m != n {
			return m > n
		}
	}
	return false
}

// FileFor is the name of a version's Mac download.
func FileFor(version string) string { return "Research-Participants-" + version + "-mac.zip" }

// Open checks a note's signature before reading a word of it.
func Open(key ed25519.PublicKey, note, sig []byte) (Note, error) {
	var n Note
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sig)))
	if err != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, note, raw) {
		return n, Problem("The newest version is not signed with this project's key, so it was ignored.")
	}
	if err := json.Unmarshal(note, &n); err != nil {
		return n, err
	}
	if n.For != "mac" || !versionForm.MatchString(n.Version) || n.File != FileFor(n.Version) || n.Size <= 0 || n.Size > mostApp {
		return n, errors.New("the note about the newest version does not make sense")
	}
	return n, nil
}

// Updater keeps one Mac app up to date.
type Updater struct {
	app, dir, version string
	key               ed25519.PublicKey
	ready             func()
	client            *http.Client

	mu      sync.Mutex
	latest  *Note
	checked time.Time
	busy    bool
	problem string
}

// New returns nil when this program is not inside the Mac app, or was built
// without a key. dir is where to leave a new app; ready is called once it is there.
func New(app, dir, version string, ready func()) (*Updater, error) {
	key, err := Key()
	if err != nil || key == nil || app == "" || dir == "" {
		return nil, err
	}
	return &Updater{app: app, dir: dir, version: version, key: key, ready: ready, client: &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 10 || via[0].URL.Scheme == "https" && r.URL.Scheme != "https" {
			return errors.New("refused a redirect")
		}
		return nil
	}}}, nil
}

// Status is what there is to tell someone.
type Status struct {
	Current string
	Latest  string // a newer version, or ""
	Checked time.Time
	Busy    bool
	Problem string // what went wrong last time
	Blocked string // why this app cannot be replaced where it is
}

func (u *Updater) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := Status{Current: u.version, Checked: u.checked, Busy: u.busy, Problem: u.problem, Blocked: u.blocked()}
	if u.latest != nil {
		s.Latest = u.latest.Version
	}
	return s
}

func (u *Updater) blocked() string {
	// macOS runs a downloaded app from a hidden read-only copy until it is moved.
	if strings.Contains(u.app, "/AppTranslocation/") {
		return "Move the app to your Applications folder and open it from there. Then it can update itself."
	}
	// The app swaps what is inside its bundle and leaves the bundle where it is, so
	// someone who owns the app can update it without being this Mac's administrator.
	for _, dir := range []string{u.app, filepath.Join(u.app, "Contents")} {
		if syscall.Access(dir, 2) != nil { // 2 asks about writing
			return "This Mac account is not allowed to change the app where it is. Move it to the Applications folder inside your home folder and open it from there, or ask whoever looks after this Mac."
		}
	}
	return ""
}

func (u *Updater) get(ctx context.Context, path string) (*http.Response, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, releases+path, nil)
	if err != nil {
		return nil, err
	}
	// Say what is asking, and nothing about who or which version.
	r.Header.Set("User-Agent", "research-participants")
	res, err := u.client.Do(r)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("%s answered %s", path, res.Status)
	}
	return res, nil
}

func (u *Updater) small(ctx context.Context, name string) ([]byte, error) {
	res, err := u.get(ctx, "/latest/download/"+name)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	return io.ReadAll(io.LimitReader(res.Body, mostNote))
}

// Look asks what the newest version is.
func (u *Updater) Look(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	n, err := u.look(ctx)
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.busy {
		return Problem("A new version is already on its way.")
	}
	u.latest, u.problem = nil, ""
	if err != nil {
		return explain(err, "GitHub could not be reached, or its answer made no sense. Try again later.")
	}
	u.checked = time.Now()
	if Newer(n.Version, u.version) {
		u.latest = &n
	}
	return nil
}

func (u *Updater) look(ctx context.Context) (Note, error) {
	note, err := u.small(ctx, NoteFile)
	if err != nil {
		return Note{}, err
	}
	sig, err := u.small(ctx, SigFile)
	if err != nil {
		return Note{}, err
	}
	return Open(u.key, note, sig)
}

// explain keeps the details in the log and gives the person something useful.
func explain(err error, otherwise string) error {
	var p Problem
	if errors.As(err, &p) {
		return p
	}
	log.Printf("updates: %v", err)
	return Problem(otherwise)
}

// Install starts fetching the version that someone was shown. It returns at once.
// If all is well the app is left ready and the program is told to stop.
func (u *Updater) Install(version string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.busy {
		return Problem("A new version is already on its way.")
	}
	if u.latest == nil || u.latest.Version != version {
		return Problem("That is no longer the newest version. Look again.")
	}
	if why := u.blocked(); why != "" {
		return Problem(why)
	}
	u.busy, u.problem = true, ""
	n := *u.latest
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		err := u.fetch(ctx, n)
		u.mu.Lock()
		if err != nil {
			u.busy = false
			u.problem = explain(err, "The new version could not be downloaded. Nothing has changed. Try again later.").Error()
		}
		u.mu.Unlock()
		if err == nil {
			log.Printf("updates: %s is ready, closing to install it", n.Version)
			u.ready()
		}
	}()
	return nil
}

func (u *Updater) fetch(ctx context.Context, n Note) error {
	if err := os.MkdirAll(u.dir, 0o700); err != nil {
		return err
	}
	work, err := os.MkdirTemp(u.dir, "work-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	file := filepath.Join(work, "app.zip")
	if err := u.download(ctx, n, file); err != nil {
		return err
	}
	if err := unpack(file, work); err != nil {
		log.Printf("updates: %v", err)
		return Problem("The new version could not be unpacked. Nothing has changed.")
	}
	app := filepath.Join(work, AppName)
	// Run it once, so that a version this Mac cannot run never replaces one that it can.
	try, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := exec.CommandContext(try, filepath.Join(app, "Contents", "MacOS", "participants"), "version").Output()
	if err != nil || strings.TrimSpace(string(out)) != n.Version {
		log.Printf("updates: the new program said %.40q, %v", out, err)
		return Problem("The new version did not start on this Mac. Nothing has changed.")
	}
	place := filepath.Join(u.dir, AppName)
	if err := os.RemoveAll(place); err != nil {
		return err
	}
	return os.Rename(app, place)
}

func (u *Updater) download(ctx context.Context, n Note, to string) error {
	res, err := u.get(ctx, "/download/v"+n.Version+"/"+n.File)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(res.Body, n.Size+1))
	if err != nil {
		return err
	}
	want, err := hex.DecodeString(n.SHA256)
	if err != nil || size != n.Size || !bytes.Equal(h.Sum(nil), want) {
		return Problem("The download does not match what was signed, so it was thrown away. Nothing has changed.")
	}
	return f.Close()
}

// unpack writes the app, and only the app, into dir.
func unpack(file, dir string) error {
	z, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer z.Close()
	left := int64(mostApp)
	for _, x := range z.File {
		if !filepath.IsLocal(x.Name) || !strings.HasPrefix(x.Name, AppName+"/") {
			return fmt.Errorf("%q does not belong in the app", x.Name)
		}
		to := filepath.Join(dir, filepath.FromSlash(x.Name))
		if x.Mode().IsDir() {
			if err := os.MkdirAll(to, 0o755); err != nil {
				return err
			}
			continue
		}
		if !x.Mode().IsRegular() {
			return fmt.Errorf("%q is not a plain file", x.Name)
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		n, err := write(x, to, left)
		if err != nil {
			return err
		}
		left -= n
	}
	return nil
}

func write(x *zip.File, to string, most int64) (int64, error) {
	r, err := x.Open()
	if err != nil {
		return 0, err
	}
	defer r.Close()
	mode := os.FileMode(0o644)
	if x.Mode()&0o100 != 0 {
		mode = 0o755
	}
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, io.LimitReader(r, most+1))
	if err == nil && n > most {
		err = errors.New("the app is too large")
	}
	if e := f.Close(); err == nil {
		err = e
	}
	return n, err
}
