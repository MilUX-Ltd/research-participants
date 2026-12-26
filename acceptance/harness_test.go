// Package acceptance drives the built program from the outside, over HTTP and
// MCP, the way a person or an assistant would. It imports none of the kit's code.
package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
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
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var program string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "participants")
	if err != nil {
		panic(err)
	}
	program = filepath.Join(dir, "participants")
	if runtime.GOOS == "windows" {
		program += ".exe"
	}
	out, err := exec.Command("go", "build", "-o", program, "../cmd/participants").CombinedOutput()
	if err != nil {
		fmt.Printf("build failed: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

type server struct {
	t     *testing.T
	url   string
	dir   string
	cmd   *exec.Cmd
	logs  *bytes.Buffer
	level string // how strict the studies made by readyStudy are
}

func start(t *testing.T, env ...string) *server {
	t.Helper()
	return startIn(t, t.TempDir(), env...)
}

func startIn(t *testing.T, dir string, env ...string) *server {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	s := &server{t: t, url: "http://" + addr, dir: dir, logs: &bytes.Buffer{}}
	s.cmd = exec.Command(program, "serve")
	s.cmd.Env = append(os.Environ(), "PARTICIPANTS_DATA="+dir, "PARTICIPANTS_ADDR="+addr)
	s.cmd.Env = append(s.cmd.Env, env...)
	s.cmd.Stdout, s.cmd.Stderr = s.logs, s.logs
	if err := s.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.stop)
	for range 100 {
		if r, err := http.Get(s.url + "/healthz"); err == nil {
			r.Body.Close()
			if r.StatusCode == 200 {
				return s
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("server did not start:\n%s", s.logs)
	return nil
}

func (s *server) stop() {
	if s.cmd.ProcessState == nil {
		s.cmd.Process.Kill()
		s.cmd.Wait()
	}
}

type browser struct {
	s *server
	c *http.Client
}

func (s *server) browser() *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{s, &http.Client{Jar: jar, Timeout: 10 * time.Second}}
}

type page struct {
	t      *testing.T
	status int
	path   string
	body   string
}

func (b *browser) read(r *http.Response, err error) page {
	b.s.t.Helper()
	if err != nil {
		b.s.t.Fatal(err)
	}
	defer r.Body.Close()
	body, _ := io.ReadAll(r.Body)
	return page{b.s.t, r.StatusCode, r.Request.URL.Path, string(body)}
}

func (b *browser) get(path string) page {
	b.s.t.Helper()
	return b.read(b.c.Get(b.abs(path)))
}

func (b *browser) abs(path string) string {
	if strings.HasPrefix(path, "http") {
		return path
	}
	return b.s.url + path
}

// post sends a form, with values given as name, value pairs.
func (b *browser) post(path string, pairs ...string) page {
	b.s.t.Helper()
	form := url.Values{}
	for i := 0; i+1 < len(pairs); i += 2 {
		form.Add(pairs[i], pairs[i+1])
	}
	return b.read(b.c.PostForm(b.abs(path), form))
}

func (p page) ok() page {
	p.t.Helper()
	if p.status != 200 {
		p.t.Fatalf("%s: status %d\n%s", p.path, p.status, text(p.body))
	}
	return p
}

func (p page) wants(status int) page {
	p.t.Helper()
	if p.status != status {
		p.t.Fatalf("%s: status %d, want %d\n%s", p.path, p.status, status, text(p.body))
	}
	return p
}

func (p page) has(parts ...string) page {
	p.t.Helper()
	for _, s := range parts {
		if !strings.Contains(p.body, s) {
			p.t.Fatalf("%s: missing %q\n%s", p.path, s, text(p.body))
		}
	}
	return p
}

func (p page) lacks(parts ...string) page {
	p.t.Helper()
	for _, s := range parts {
		if strings.Contains(p.body, s) {
			p.t.Fatalf("%s: should not contain %q", p.path, s)
		}
	}
	return p
}

func (p page) find(re string) string {
	p.t.Helper()
	m := regexp.MustCompile(re).FindStringSubmatch(p.body)
	if m == nil {
		p.t.Fatalf("%s: nothing matches %s\n%s", p.path, re, text(p.body))
	}
	return m[len(m)-1]
}

var tags = regexp.MustCompile(`(?s)<[^>]*>|\s+`)

func text(html string) string { return tags.ReplaceAllString(html, " ") }

const password = "correct horse battery"

// admin sets up the kit, with everything outside a study, and the studies made
// by readyStudy, at one level.
func (s *server) admin(level string) *browser {
	s.t.Helper()
	b := s.browser()
	b.post("/setup", "name", "Ada Admin", "email", "ada@example.org", "password", password, "again", password).ok()
	b.post("/policy", "preset", level).ok()
	s.level = level
	return b
}

// rules changes some of a study's own controls.
func (b *browser) rules(study string, pairs ...string) page {
	b.s.t.Helper()
	return b.post(study+"/rules/controls", pairs...)
}

func (s *server) login(email string) *browser {
	s.t.Helper()
	b := s.browser()
	b.post("/login", "email", email, "password", password).ok().lacks("Sign in to")
	return b
}

func (b *browser) participant(pairs ...string) string {
	b.s.t.Helper()
	return b.post("/participants", pairs...).ok().path
}

// readyStudy makes a study with one screener question and published consent, open for recruitment.
func (b *browser) readyStudy(title string) string {
	b.s.t.Helper()
	path := b.post("/studies", "level", b.s.level, "title", title, "purpose", "Learn how people book kit", "lawful_basis", "consent").ok().path
	b.post(path+"/edit", "title", title, "purpose", "Learn how people book kit", "lawful_basis", "consent", "target", "5",
		"ethics_status", "not_required", "ethics_ref", "Screened by the sponsor", "gatekeeper", "Unit sponsor agreed", "ai_allowed", "on").ok()
	b.post(path+"/consent", "title", "Taking part", "info", "What this research is for.",
		"statement", "I agree to take part", "kind", "required",
		"statement", "AI tools may process what I say", "kind", "ai",
		"statement", "", "kind", "optional").ok()
	b.post(path+"/screener", "label", "How often do you book kit?", "kind", "single", "options", "Weekly\nNever", "accept", "Weekly", "required", "on").ok()
	b.post(path+"/status", "status", "recruiting").ok().has("Recruiting")
	return path
}

type bearer struct{ token string }

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(r)
}

func (b *browser) token() string {
	b.s.t.Helper()
	return b.post("/account/tokens", "name", "Test assistant", "days", "30").ok().find(`(rp_[A-Za-z0-9_-]{20,})`)
}

type assistant struct {
	t *testing.T
	c *mcp.ClientSession
}

func (s *server) connect(token string) (*assistant, error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	c, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{
		Endpoint: s.url + "/mcp", HTTPClient: &http.Client{Transport: bearer{token}},
	}, nil)
	if err != nil {
		return nil, err
	}
	s.t.Cleanup(func() { c.Close() })
	return &assistant{s.t, c}, nil
}

func (s *server) assistant(token string) *assistant {
	s.t.Helper()
	a, err := s.connect(token)
	if err != nil {
		s.t.Fatal(err)
	}
	return a
}

func (a *assistant) tools() string {
	a.t.Helper()
	res, err := a.c.ListTools(context.Background(), nil)
	if err != nil {
		a.t.Fatal(err)
	}
	var names []string
	for _, t := range res.Tools {
		names = append(names, t.Name)
	}
	return " " + strings.Join(names, " ") + " "
}

// call returns the tool's text and whether it reported an error.
func (a *assistant) call(name string, args map[string]any) (string, bool) {
	a.t.Helper()
	res, err := a.c.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return err.Error(), true
	}
	out, _ := json.Marshal(res.StructuredContent)
	for _, c := range res.Content {
		if t, ok := c.(*mcp.TextContent); ok {
			out = append(out, t.Text...)
		}
	}
	return string(out), res.IsError
}

func (a *assistant) must(name string, args map[string]any) string {
	a.t.Helper()
	out, failed := a.call(name, args)
	if failed {
		a.t.Fatalf("%s failed: %s", name, out)
	}
	return out
}
