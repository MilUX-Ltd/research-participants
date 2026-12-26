package acceptance

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

const appName = "Research Participants.app"

// releases stands in for the project's releases page.
type releases struct {
	*httptest.Server
	mu    sync.Mutex
	files map[string][]byte
	asked []string
	agent string
}

func (f *releases) put(path string, body []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[path] = body
}

func (f *releases) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.asked)
}

func newReleases(t *testing.T) *releases {
	f := &releases{files: map[string][]byte{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.asked = append(f.asked, r.URL.String())
		f.agent = r.UserAgent()
		if b, ok := f.files[r.URL.Path]; ok {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(f.Close)
	return f
}

// appZip packs a stand-in for the Mac app whose program says it is version.
func appZip(t *testing.T, version string, extra ...string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	add := func(name, body string) {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(0o755)
		w, err := z.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	add(appName+"/Contents/MacOS/participants", "#!/bin/sh\necho "+version+"\n")
	for _, name := range extra {
		add(name, "x")
	}
	z.Close()
	return b.Bytes()
}

// publish puts a signed release up as the newest one.
func (f *releases) publish(key ed25519.PrivateKey, version string, app []byte) {
	name := "Research-Participants-" + version + "-mac.zip"
	note, _ := json.Marshal(map[string]any{"for": "mac", "version": version, "file": name, "sha256": fmt.Sprintf("%x", sha256.Sum256(app)), "size": len(app)})
	f.put("/latest/download/update-mac.json", note)
	f.put("/latest/download/update-mac.json.sig", []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, note))))
	f.put("/download/v"+version+"/"+name, app)
}

// updatable builds a program at version 1.0.0 that trusts key and looks at address.
func updatable(t *testing.T, key ed25519.PublicKey, address string) string {
	t.Helper()
	wire := append([]byte("\x00\x00\x00\x0bssh-ed25519\x00\x00\x00\x20"), key...)
	line := "ssh-ed25519 " + base64.StdEncoding.EncodeToString(wire) + " test"
	built := filepath.Join(t.TempDir(), "participants")
	const pkg = "github.com/milux-ltd/research-participants/internal/update"
	out, err := exec.Command("go", "build", "-ldflags", fmt.Sprintf("-X main.version=1.0.0 -X '%s.publicKey=%s' -X %s.releases=%s", pkg, line, pkg, address), "-o", built, "../cmd/participants").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return built
}

// AT-44: with an administrator's say-so, the Mac app looks for a new version and
// installs it when they press the button. It takes only what our key has signed.
func TestUpdateTheMacApp(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a Mac app cannot be run or replaced on Windows")
	}
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	_, stranger, _ := ed25519.GenerateKey(rand.Reader)
	f := newReleases(t)
	usual := program
	program = updatable(t, pub, f.URL)
	defer func() { program = usual }()

	place := t.TempDir()
	app, staged := filepath.Join(place, "Applications", appName), filepath.Join(place, "staged")
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.publish(key, "1.1.0", appZip(t, "1.1.0"))
	s := start(t, "PARTICIPANTS_APP_PATH="+app, "PARTICIPANTS_UPDATE_DIR="+staged)
	b := s.admin("permissive")

	// Off whatever the preset, and silent while it is off.
	b.get("/updates").ok().has("1.0.0", "never looks").lacks("Update to")
	b.post("/updates/look").wants(422)
	b.post("/updates/install", "version", "1.1.0").wants(422)
	if n := f.count(); n != 0 {
		t.Fatalf("asked for %d files while switched off: %v", n, f.asked)
	}

	b.post("/updates/look", "update_checks", "on").ok().has("Version 1.1.0 is out", "Update to 1.1.0")
	b.get("/").ok().has("Version 1.1.0 is out")
	if strings.Contains(f.agent, "1.0.0") || strings.Contains(strings.Join(f.asked, " "), "?") {
		t.Errorf("the request says more than it needs to: %s %v", f.agent, f.asked)
	}

	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	rae := s.login("rae@example.org")
	rae.get("/updates").wants(403)
	rae.post("/updates/install", "version", "1.1.0").wants(403)
	rae.get("/").ok().lacks("1.1.0")

	refused := func(what string, says string) {
		t.Helper()
		eventually(t, what, func() bool { return strings.Contains(b.get("/updates").body, says) })
		if _, err := os.Stat(filepath.Join(staged, appName)); err == nil {
			t.Errorf("%s: left something ready to install", what)
		}
	}
	// Someone else's signature.
	f.publish(stranger, "1.2.0", appZip(t, "1.2.0"))
	b.post("/updates/look").wants(422).has("not signed")
	// An older version, truly signed.
	f.publish(key, "0.9.0", appZip(t, "0.9.0"))
	b.post("/updates/look").ok().has("newest version").lacks("Update to")
	// The right note, with another file behind it.
	f.publish(key, "1.1.0", appZip(t, "1.1.0"))
	b.post("/updates/look").ok()
	name := "/download/v1.1.0/Research-Participants-1.1.0-mac.zip"
	good := f.files[name]
	bad := bytes.Clone(good)
	bad[len(bad)/2] ^= 1
	f.put(name, bad)
	b.post("/updates/install", "version", "1.1.0").ok()
	refused("a changed file", "does not match")
	// Signed, but it would write outside its folder, or is not what it says.
	f.publish(key, "1.1.0", appZip(t, "1.1.0", "../escaped"))
	b.post("/updates/look").ok()
	b.post("/updates/install", "version", "1.1.0").ok()
	refused("a file outside the app", "could not be unpacked")
	if _, err := os.Stat(filepath.Join(place, "escaped")); err == nil {
		t.Error("wrote outside its folder")
	}
	f.publish(key, "1.1.0", appZip(t, "1.0.5"))
	b.post("/updates/look").ok()
	b.post("/updates/install", "version", "1.1.0").ok()
	refused("the wrong program", "did not start")
	// Only the version someone was shown.
	b.post("/updates/install", "version", "1.3.0").wants(422)

	f.publish(key, "1.1.0", appZip(t, "1.1.0"))
	b.post("/updates/look").ok()
	b.post("/updates/install", "version", "1.1.0").ok().has("closes and opens again")
	err := s.cmd.Wait()
	if code := s.cmd.ProcessState.ExitCode(); code != 75 {
		t.Fatalf("exit %d (%v), want 75\n%s", code, err, s.logs)
	}
	got, err := exec.Command(filepath.Join(staged, appName, "Contents/MacOS/participants")).Output()
	if err != nil || strings.TrimSpace(string(got)) != "1.1.0" {
		t.Errorf("staged app says %q, %v", got, err)
	}
	// The press is on record.
	s.again().login("ada@example.org").get("/audit").ok().has("kit.update", "1.0.0 to 1.1.0")
}

// AT-46: someone whose app cannot be replaced is told why, and nothing is fetched.
func TestUpdateBlocked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a Mac app cannot be run or replaced on Windows")
	}
	pub, key, _ := ed25519.GenerateKey(rand.Reader)
	f := newReleases(t)
	f.publish(key, "1.1.0", appZip(t, "1.1.0"))
	usual := program
	program = updatable(t, pub, f.URL)
	defer func() { program = usual }()
	places := map[string]string{"/private/AppTranslocation/X/d/" + appName: "Move the app to your Applications folder"}
	if os.Getuid() != 0 { // root may write anywhere
		locked := filepath.Join(t.TempDir(), appName)
		if err := os.MkdirAll(filepath.Join(locked, "Contents"), 0o755); err != nil {
			t.Fatal(err)
		}
		os.Chmod(locked, 0o555)
		defer os.Chmod(locked, 0o755)
		places[locked] = "not allowed to change the app"
	}
	for app, says := range places {
		s := start(t, "PARTICIPANTS_APP_PATH="+app, "PARTICIPANTS_UPDATE_DIR="+t.TempDir())
		b := s.admin("government")
		b.post("/policy/controls", "update_checks", "on").ok()
		b.post("/updates/look").ok().has("Version 1.1.0 is out", says).lacks("Update to 1.1.0")
		b.post("/updates/install", "version", "1.1.0").wants(422).has(says)
		b.get("/audit").ok().lacks("kit.update")
	}
}

// AT-45: everywhere but the Mac app, there is no update page and no request.
func TestUpdatesOnlyInTheMacApp(t *testing.T) {
	s := start(t)
	b := s.admin("permissive")
	b.get("/updates").wants(404)
	b.get("/settings").ok().lacks(`href="/updates"`)
}
