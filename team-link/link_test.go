package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha1"
	"crypto/tls"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// These tests drive the built Team Link and the real, unchanged kit from
// outside. KIT is the path of a built `participants` program.

var program string

func TestMain(m *testing.M) {
	if program = os.Getenv("TEAMLINK"); program != "" {
		os.Exit(m.Run())
	}
	dir, _ := os.MkdirTemp("", "teamlink")
	program = filepath.Join(dir, "team-link.exe")
	if out, err := exec.Command("go", "build", "-o", program, ".").CombinedOutput(); err != nil {
		fmt.Printf("%s", out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func free(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, p, _ := net.SplitHostPort(l.Addr().String())
	return p
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(b []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(b)
}
func (s *syncBuffer) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func launch(t *testing.T, bin, want string, env ...string) (*exec.Cmd, string) {
	t.Helper()
	c := exec.Command(bin)
	out := &syncBuffer{}
	c.Stdout, c.Stderr = out, out
	c.Env = append(os.Environ(), env...)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	for range 200 {
		if m := regexp.MustCompile(want).FindString(out.String()); m != "" {
			return c, m
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("did not start: %s", out)
	return nil, ""
}

type browser struct {
	t    *testing.T
	base string
	c    *http.Client
}

type page struct {
	status     int
	path, body string
}

func newBrowser(t *testing.T, base string) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{t, base, &http.Client{Jar: jar, Timeout: 50 * time.Second}}
}

func (b *browser) do(res *http.Response, err error) page {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
	defer res.Body.Close()
	x, _ := io.ReadAll(res.Body)
	return page{res.StatusCode, res.Request.URL.Path, string(x)}
}
func (b *browser) get(p string) page { b.t.Helper(); return b.do(b.c.Get(b.base + p)) }
func (b *browser) post(p string, kv ...string) page {
	b.t.Helper()
	f := url.Values{}
	for i := 0; i < len(kv); i += 2 {
		f.Add(kv[i], kv[i+1])
	}
	return b.do(b.c.PostForm(b.base+p, f))
}

func (b *browser) must(p page, status int, has string) page {
	b.t.Helper()
	if p.status != status || !strings.Contains(p.body, has) {
		b.t.Fatalf("%s: got %d, want %d with %q\n%s", p.path, p.status, status, has, regexp.MustCompile(`(?s)<[^>]*>|\s+`).ReplaceAllString(p.body, " "))
	}
	return p
}

func find(t *testing.T, p page, re string) string {
	t.Helper()
	m := regexp.MustCompile(re).FindStringSubmatch(p.body)
	if m == nil {
		t.Fatalf("%s: nothing like %s\n%s", p.path, re, p.body)
	}
	return m[1]
}

func totp(secret string) string {
	k, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	var c [8]byte
	binary.BigEndian.PutUint64(c[:], uint64(time.Now().Unix()/30))
	h := hmac.New(sha1.New, k)
	h.Write(c[:])
	s := h.Sum(nil)
	o := s[19] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(s[o:])&0x7fffffff)%1_000_000)
}

const password = "correct horse battery"

type kitRun struct {
	dir, port string
	cmd       *exec.Cmd
	admin     *browser
}

func kit(t *testing.T) *kitRun {
	bin := os.Getenv("KIT")
	if bin == "" {
		t.Skip("set KIT to a built participants program")
	}
	k := &kitRun{dir: t.TempDir(), port: free(t)}
	k.start(t)
	k.admin = newBrowser(t, "http://127.0.0.1:"+k.port)
	k.admin.must(k.admin.post("/setup", "name", "Ada Admin", "email", "ada@example.org", "password", password, "again", password), 200, "")
	k.admin.must(k.admin.post("/policy", "preset", "standard"), 200, "")
	for i := range 5 {
		k.admin.must(k.admin.post("/users", "name", fmt.Sprintf("Cole %d", i), "email", fmt.Sprintf("c%d@example.org", i), "password", password, "role", map[bool]string{true: "researcher", false: "admin"}[i == 4]), 200, "")
	}
	return k
}

func (k *kitRun) start(t *testing.T) {
	k.cmd, _ = launch(t, os.Getenv("KIT"), "is running at", "PARTICIPANTS_DATA="+k.dir, "PARTICIPANTS_ADDR=127.0.0.1:"+k.port)
}

type link struct {
	*browser
	dir, port, pages, office string
	cmd                      *exec.Cmd
	env                      []string
}

func teamLink(t *testing.T, kitPort string) *link {
	l := &link{dir: t.TempDir(), port: free(t), pages: free(t), office: free(t)}
	l.env = []string{"TEAMLINK_NO_BROWSER=1", "TEAMLINK_DATA=" + l.dir, "TEAMLINK_KIT=http://127.0.0.1:" + kitPort, "TEAMLINK_PORT=" + l.port, "TEAMLINK_PAGES_PORT=" + l.pages, "TEAMLINK_OFFICE_PORT=" + l.office}
	l.open(t)
	return l
}

func (l *link) open(t *testing.T) {
	var at string
	l.cmd, at = launch(t, program, `http://\S+`, l.env...)
	l.browser = newBrowser(t, "http://127.0.0.1:"+l.port)
	l.must(l.do(l.c.Get(at)), 200, "Share the kit with your team")
}

func (l *link) kill() { l.cmd.Process.Kill(); l.cmd.Wait() }

// share starts sharing by one route and lets one computer in, comparing the numbers.
func (l *link) share(route, folder string) page {
	l.t.Helper()
	return l.must(l.post("/lead/start", "route", route, "folder", folder, "allowed", "on"), 200, "Sharing is on")
}

func (l *link) code(name string) string {
	l.t.Helper()
	return find(l.t, l.must(l.post("/lead/invite", "name", name), 200, "Join code"), `(TL1-[\w-]+)`)
}

const number = `mono">(\d{3} \d{3})<`

func (l *link) letIn(t *testing.T, name, folder string, kitPort string) *link {
	t.Helper()
	c := teamLink(t, kitPort)
	shown := find(t, c.must(c.post("/join", "code", l.code(name), "folder", folder), 200, "Read this number"), number)
	w := l.must(l.get("/lead"), 200, name)
	if got := find(t, w, number); got != shown {
		t.Fatalf("numbers differ: %s and %s", got, shown)
	}
	if p := c.kit().get("/login"); p.status != 403 {
		t.Fatalf("not let in yet, but the kit answered %d", p.status)
	}
	l.must(l.post("/lead/let", "id", find(t, w, `name="id" value="(\w+)"`)), 200, "Computers you have let in")
	c.must(c.get("/join"), 200, "You are connected")
	return c
}

func (l *link) kit() *browser { return newBrowser(l.t, "http://127.0.0.1:"+l.pages) }

func signIn(t *testing.T, b *browser, who string) {
	t.Helper()
	p := b.must(b.post("/login", "email", who, "password", password), 200, "second sign-in step")
	b.must(b.post("/login/code", "code", totp(find(t, p, `class="mono">([A-Z2-7]{32})<`))), 200, "Signed in as")
}

func routes(t *testing.T, fn func(t *testing.T, route, folder string)) {
	for _, r := range []string{"office", "drive"} {
		t.Run(r, func(t *testing.T) {
			t.Parallel()
			f := ""
			if r == "drive" {
				f = drive(t)
			}
			fn(t, r, f)
		})
	}
}

// drive is a new folder, on the shared drive named by DRIVE if there is one.
func drive(t *testing.T) string {
	d, err := os.MkdirTemp(os.Getenv("DRIVE"), "team")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func always(k *kitRun) {
	k.admin.t.Helper()
	k.admin.must(k.admin.post("/policy/controls", "mfa", "always"), 200, "")
	signedIn := k.admin.get("/login/code")
	k.admin.must(k.admin.post("/login/code", "code", totp(find(k.admin.t, signedIn, `class="mono">([A-Z2-7]{32})<`))), 200, "Signed in as")
}

// A team works at once, by either route, and nothing is lost.
func TestTeamWorksTogether(t *testing.T) {
	routes(t, func(t *testing.T, route, folder string) {
		k := kit(t)
		always(k)
		lead := teamLink(t, k.port)
		lead.share(route, folder)
		var bs []*browser
		for i := range 5 {
			b := lead.letIn(t, fmt.Sprintf("Laptop %d", i), folder, "1").kit()
			signIn(t, b, fmt.Sprintf("c%d@example.org", i))
			bs = append(bs, b)
		}
		began := time.Now()
		var wg sync.WaitGroup
		for i, b := range bs[:4] {
			wg.Go(func() {
				for j := range 15 {
					if p := b.post("/participants", "name", fmt.Sprintf("Zebedee %d %d", i, j), "email", fmt.Sprintf("p%d-%d@example.org", i, j)); p.status != 200 {
						t.Errorf("adding: %d", p.status)
					}
				}
			})
		}
		wg.Wait()
		t.Logf("%s: about %v a page, four people at once", route, (time.Since(began) / 30).Round(time.Millisecond))
		if n := strings.Count(k.admin.get("/participants/export.csv").body, "@example.org"); n != 60 {
			t.Fatalf("%d people saved, want 60", n)
		}
		out, err := func() ([]byte, error) {
			c := exec.Command(os.Getenv("KIT"), "verify-audit")
			c.Env = append(os.Environ(), "PARTICIPANTS_DATA="+k.dir)
			return c.CombinedOutput()
		}()
		if err != nil {
			t.Fatalf("audit: %s", out)
		}
		// The kit's own rules still hold for a researcher.
		for _, p := range []string{"/participants/1", "/policy", "/audit"} {
			if x := bs[4].get(p); x.status == 200 {
				t.Errorf("a researcher opened %s", p)
			}
		}
		if route == "drive" {
			filepath.Walk(folder, func(p string, i os.FileInfo, err error) error {
				if err == nil && i.Mode().IsRegular() {
					b, _ := os.ReadFile(p)
					if bytes.Contains(b, []byte("Zebedee")) || bytes.Contains(b, []byte("example.org")) || bytes.Contains(b, []byte("HTTP/1.1")) {
						t.Errorf("%s can be read", p)
					}
					if strings.HasSuffix(p, ".ask") || strings.HasSuffix(p, ".answer") {
						t.Errorf("%s was left behind", p)
					}
				}
				return nil
			})
		}
	})
}

// Without the second step switched on, nobody gets in through Team Link.
func TestSecondStepIsNeeded(t *testing.T) {
	routes(t, func(t *testing.T, route, folder string) {
		k := kit(t)
		lead := teamLink(t, k.port)
		lead.share(route, folder)
		b := lead.letIn(t, "Laptop", folder, "1").kit()
		b.must(b.post("/login", "email", "c0@example.org", "password", password), 403, "Second sign-in step")
		if p := b.get("/participants"); p.path != "/login" {
			t.Fatalf("signed in anyway, at %s", p.path)
		}
		b.must(b.post("/login", "email", "c0@example.org", "password", "wrong password here"), 422, "problem")
	})
}

func TestShutOut(t *testing.T) {
	routes(t, func(t *testing.T, route, folder string) {
		k := kit(t)
		always(k)
		lead := teamLink(t, k.port)
		lead.share(route, folder)

		// A code works once.
		code := lead.code("First")
		one, two := teamLink(t, "1"), teamLink(t, "1")
		one.must(one.post("/join", "code", code, "folder", folder), 200, "Read this number")
		if p := two.post("/join", "code", code, "folder", folder); p.status != 422 {
			t.Errorf("a code worked twice: %d", p.status)
		}
		id := find(t, lead.get("/lead"), `name="id" value="(\w+)"`)
		lead.post("/lead/remove", "id", id)
		if strings.Contains(one.get("/join").body, "You are connected") {
			t.Error("a refused computer is connected")
		}

		c := lead.letIn(t, "Second", folder, "1")
		b := c.kit()
		signIn(t, b, "c1@example.org")

		// Parts of the kit that are only for the lead's computer.
		for _, p := range []string{"/mcp", "/%6dcp", "/setup", "/login/sso", "/login/new/x", "/login/unlock/x", "/x/../mcp"} {
			if x := b.get(p); x.status != 403 {
				t.Errorf("%s answered %d", p, x.status)
			}
		}
		// Another web site, or another name for this computer.
		r, _ := http.NewRequest("POST", b.base+"/participants", strings.NewReader("name=x"))
		r.Header.Set("Origin", "https://bad.example.org")
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if x := b.do(b.c.Do(r)); x.status != 403 {
			t.Errorf("a form from another site got %d", x.status)
		}
		r, _ = http.NewRequest("GET", b.base+"/", nil)
		r.Host = "bad.example.org"
		if x := b.do(b.c.Do(r)); x.status != 421 {
			t.Errorf("another host name got %d", x.status)
		}
		// Team Link's own pages need the key from its window.
		if x := newBrowser(t, lead.base).get("/lead"); x.status != 403 {
			t.Errorf("own pages without the key: %d", x.status)
		}

		// The lead's app closes and opens again: colleagues carry on without a new code.
		lead.kill()
		lead.open(t)
		lead.share(route, folder)
		b.must(b.get("/participants"), 200, "Signed in as")

		// Removed: shut out at once, though still signed in.
		id = find(t, lead.get("/lead"), `name="id" value="(\w+)"`)
		lead.post("/lead/remove", "id", id)
		c2 := make(chan page, 1)
		go func() { c2 <- b.get("/participants") }()
		if x := <-c2; x.status == 200 {
			t.Error("a removed computer still sees the kit")
		} else if x.status != 403 {
			t.Errorf("a removed computer was told %d", x.status)
		}
	})
}

// A stranger on the network gets nothing, and a false lead is not believed.
func TestStrangersOnTheNetwork(t *testing.T) {
	k := kit(t)
	lead := teamLink(t, k.port)
	lead.share("office", "")
	me, _ := newIdentity()
	cert, _ := me.tls()
	for name, conf := range map[string]*tls.Config{
		"no certificate": {InsecureSkipVerify: true},
		"unknown":        {InsecureSkipVerify: true, Certificates: []tls.Certificate{cert}},
	} {
		c := http.Client{Transport: &http.Transport{TLSClientConfig: conf}, Timeout: 5 * time.Second}
		for _, p := range []string{"/login", "/", "/static/style.css"} {
			res, err := c.Get("https://127.0.0.1:" + lead.office + p)
			if err == nil && res.StatusCode != 403 {
				t.Errorf("%s got %d for %s", name, res.StatusCode, p)
			}
		}
	}
	if res, err := http.Get("http://127.0.0.1:" + lead.office + "/login"); err == nil && res.StatusCode != 400 {
		t.Errorf("without encryption: %d", res.StatusCode)
	}
	code, err := readCode(lead.code("Someone"))
	if err != nil {
		t.Fatal(err)
	}
	code.Office = fingerprint(me.Cert)
	rt, _ := officeRoute(me, code)
	if _, err := ask(rt, joinAsk{}); err == nil || !strings.Contains(err.Error(), "not the lead's computer") {
		t.Errorf("a false lead was believed: %v", err)
	}
}

// Someone who can change files on the drive cannot repeat or alter a request.
func TestDriveTampering(t *testing.T) {
	folder := drive(t)
	st, err := openStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other, _ := newIdentity()
	id := newID()
	st.change(func(s *State) error {
		s.Computers = []Computer{{ID: id, Drive: other.drivePublic(), Let: true}}
		return nil
	})
	var mu sync.Mutex
	done := 0
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { mu.Lock(); done++; mu.Unlock(); fmt.Fprint(w, "ok") })
	stop, err := shareDrive(st, h, folder)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	keys, _ := sharedPair(other.Drive, st.get().Me.drivePublic(), id)
	d, err := newDriveRoute(folder, id, keys)
	if err != nil {
		t.Fatal(err)
	}
	dir, _ := d.open()
	run, err := d.hello(dir)
	if err != nil {
		t.Fatal(err)
	}
	sealed := func(about string) []byte {
		return seal(keys.ask, about, []byte(`{"Run":"`+run+`","HTTP":"`+"R0VUIC8gSFRUUC8xLjENCkhvc3Q6IHgNCg0K"+`"}`))
	}
	put := func(name string, b []byte) {
		os.WriteFile(filepath.Join(folder, driveFolder, id, name+".answer"), nil, 0o600)
		os.WriteFile(filepath.Join(folder, driveFolder, id, name+".ask"), b, 0o600)
		d.ring(dir, name)
		time.Sleep(400 * time.Millisecond)
	}
	count := func(want int, what string) {
		t.Helper()
		mu.Lock()
		defer mu.Unlock()
		if done != want {
			t.Errorf("%s: carried out %d times, want %d", what, done, want)
		}
	}
	a, b := newID(), newID()
	raw := sealed(a)
	put(a, raw)
	count(1, "a true request")
	put(a, raw)
	count(1, "the same file again")
	put(b, raw)
	count(1, "the same request under another name")
	bad := sealed(newID())
	bad[20] ^= 1
	put(newID(), bad)
	count(1, "an altered request")
	stop()
	if stop, err = shareDrive(st, h, folder); err != nil {
		t.Fatal(err)
	}
	defer stop()
	time.Sleep(time.Second)
	put(a, raw)
	count(1, "an old request after the app starts again")
}
