package acceptance

import (
	"bufio"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"html"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// again stops the kit and starts it on the same data, which also makes it look
// for reminders at once.
func (s *server) again(env ...string) *server {
	s.t.Helper()
	s.stop()
	return startIn(s.t, s.dir, env...)
}

// eventually waits for work the kit does on its own.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for range 60 {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// booked makes a study with one person booked into a session that starts after the given time.
func (b *browser) booked(in time.Duration, person ...string) string {
	b.s.t.Helper()
	study := b.readyStudy("Reminded")
	b.participant(person...)
	b.post(study+"/people", "participant", "P-0001").ok()
	b.post(study+"/sessions", "starts", time.Now().Add(in).Format("2006-01-02T15:04"), "minutes", "30").ok()
	b.post(study+"/sessions/1", "participant", "P-0001").ok()
	return study
}

// AT-30: a reminder is prepared once, from approved wording, for a person to
// send. Nobody is reminded who has just booked, or who should not be contacted.
func TestRemindersArePrepared(t *testing.T) {
	s := start(t)
	b := s.admin("government")
	study := b.booked(20*time.Hour, "name", "Remy Minded", "email", "remy@example.org")
	s = s.again()
	b = s.login("ada@example.org")
	time.Sleep(300 * time.Millisecond)
	b.get(study + "/messages").ok().has("No messages yet") // booked inside the reminder time

	b.post(study+"/sessions", "starts", time.Now().Add(40*time.Hour).Format("2006-01-02T15:04"), "minutes", "30").ok()
	b.post(study+"/sessions/2", "participant", "P-0001").ok()
	b.post("/policy/controls", "reminder_hours", "72").ok()
	b.post("/participants/1/status", "status", "paused").ok()
	s = s.again()
	b = s.login("ada@example.org")
	time.Sleep(300 * time.Millisecond)
	b.get(study + "/messages").ok().has("No messages yet") // paused

	b.post("/participants/1/status", "status", "active").ok()
	s = s.again()
	b = s.login("ada@example.org")
	eventually(t, "a prepared reminder", func() bool { return strings.Contains(b.get(study+"/messages").body, "Draft") })
	b.get("/").ok().has("1 reminder to send")
	b.get(study+"/messages/1").ok().has("Dear Remy Minded", "This is a reminder")
	b.get("/audit").ok().has("the kit").lacks("Remy")

	s = s.again()
	b = s.login("ada@example.org")
	time.Sleep(300 * time.Millisecond)
	if n := strings.Count(b.get(study+"/messages").body, "/messages/1\"") + strings.Count(b.get(study+"/messages").body, "/messages/2\""); n != 1 {
		t.Errorf("%d reminders, want 1", n)
	}
	b.post(study+"/messages/1", "do", "sent_by_hand").ok()
	b.get("/").ok().lacks("to send")
	b.post("/policy/controls", "reminders", "sometimes").wants(422)
}

// mailbox is a mail server that offers encryption and keeps what it is sent.
type mailbox struct {
	port, cert string
	mu         sync.Mutex
	got        []string
}

func (m *mailbox) all() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return strings.Join(m.got, "\n====\n")
}

func mailServer(t *testing.T) *mailbox {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IPAddresses: []net.IP{net.IPv4(127, 0, 0, 1)}, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	_, port, _ := net.SplitHostPort(l.Addr().String())
	m := &mailbox{port: port, cert: filepath.Join(t.TempDir(), "ca.pem")}
	os.WriteFile(m.cert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600)
	conf := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go m.talk(c, conf)
		}
	}()
	return m
}

func (m *mailbox) talk(c net.Conn, conf *tls.Config) {
	defer func() { c.Close() }()
	io.WriteString(c, "220 test\r\n")
	r, body := bufio.NewReader(c), false
	var text strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		verb := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case body && verb == ".":
			body = false
			head, enc, _ := strings.Cut(text.String(), "\r\n\r\n")
			plain, _ := base64.StdEncoding.DecodeString(strings.ReplaceAll(enc, "\r\n", ""))
			m.mu.Lock()
			m.got = append(m.got, head+"\n\n"+string(plain))
			m.mu.Unlock()
			io.WriteString(c, "250 ok\r\n")
		case body:
			text.WriteString(line)
		case strings.HasPrefix(verb, "EHLO"):
			io.WriteString(c, "250-test\r\n250 STARTTLS\r\n")
		case verb == "STARTTLS":
			io.WriteString(c, "220 go\r\n")
			c = tls.Server(c, conf)
			r = bufio.NewReader(c)
		case verb == "DATA":
			body = true
			text.Reset()
			io.WriteString(c, "354 go\r\n")
		case verb == "QUIT":
			io.WriteString(c, "221 bye\r\n")
			return
		default:
			io.WriteString(c, "250 ok\r\n")
		}
	}
}

func (m *mailbox) env() []string {
	return []string{"PARTICIPANTS_SMTP_HOST=127.0.0.1", "PARTICIPANTS_SMTP_PORT=" + m.port, "PARTICIPANTS_SMTP_FROM=research@example.org", "SSL_CERT_FILE=" + m.cert}
}

// AT-31: where the controls allow it, the kit emails the reminder itself, once.
// With email switched off it only prepares one, whatever the reminder control says.
func TestRemindersAreEmailed(t *testing.T) {
	m := mailServer(t)
	s := start(t, m.env()...)
	b := s.admin("standard")
	study := b.booked(40*time.Hour, "name", "Remy Minded", "email", "remy@example.org")
	b.post("/policy/controls", "reminder_hours", "72").ok()
	s = s.again(m.env()...)
	eventually(t, "the email", func() bool { return strings.Contains(m.all(), "Dear Remy Minded") })
	if got := m.all(); !strings.Contains(got, "To: remy@example.org") || strings.Contains(got, "{{") {
		t.Errorf("unexpected message:\n%s", got)
	}
	b = s.login("ada@example.org")
	eventually(t, "the record of sending", func() bool { return strings.Contains(b.get(study+"/messages").body, "Sent") })
	b.get("/").ok().lacks("to send")
	s = s.again(m.env()...)
	time.Sleep(300 * time.Millisecond)
	if n := strings.Count(m.all(), "Dear Remy"); n != 1 {
		t.Errorf("%d emails, want 1", n)
	}

	b = s.login("ada@example.org")
	b.post(study+"/sessions", "starts", time.Now().Add(80*time.Hour).Format("2006-01-02T15:04"), "minutes", "30").ok()
	b.post(study+"/sessions/2", "participant", "P-0001").ok()
	b.post("/policy/controls", "outbound_email", "off", "reminder_hours", "96").ok()
	s = s.again(m.env()...)
	b = s.login("ada@example.org")
	eventually(t, "a prepared reminder", func() bool { return strings.Contains(b.get(study+"/messages").body, "Draft") })
	if n := strings.Count(m.all(), "Dear Remy"); n != 1 {
		t.Errorf("an email went out with email switched off")
	}
}

// provider is an identity provider that signs in whoever the test says.
type provider struct {
	*httptest.Server
	key    *rsa.PrivateKey
	mu     sync.Mutex
	claims map[string]any
	nonces map[string]string
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func identityProvider(t *testing.T) *provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &provider{key: key, nonces: map[string]string{}}
	mux := http.NewServeMux()
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"issuer": p.URL, "authorization_endpoint": p.URL + "/auth", "token_endpoint": p.URL + "/token", "jwks_uri": p.URL + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"}, "response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"}})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"keys": []any{map[string]string{"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "1", "n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes())}}})
	})
	mux.HandleFunc("/auth", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("state") == "" || q.Get("nonce") == "" {
			http.Error(w, "missing protection", 400)
			return
		}
		p.mu.Lock()
		p.nonces["code-"+q.Get("nonce")] = q.Get("nonce")
		p.mu.Unlock()
		http.Redirect(w, r, q.Get("redirect_uri")+"?"+url.Values{"code": {"code-" + q.Get("nonce")}, "state": {q.Get("state")}}.Encode(), http.StatusFound)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		nonce, ok := p.nonces[r.FormValue("code")]
		if !ok || r.FormValue("code_verifier") == "" {
			http.Error(w, "bad code", 400)
			return
		}
		c := map[string]any{"iss": p.URL, "aud": "kit", "nonce": nonce, "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix()}
		for k, v := range p.claims {
			c[k] = v
		}
		body, _ := json.Marshal(c)
		signed := b64([]byte(`{"alg":"RS256","kid":"1"}`)) + "." + b64(body)
		sum := sha256.Sum256([]byte(signed))
		sig, _ := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
		reply(w, map[string]any{"access_token": "x", "token_type": "Bearer", "id_token": signed + "." + b64(sig)})
	})
	return p
}

func (p *provider) env() []string {
	return []string{"PARTICIPANTS_OIDC_ISSUER=" + p.URL, "PARTICIPANTS_OIDC_CLIENT_ID=kit", "PARTICIPANTS_OIDC_CLIENT_SECRET=shh", "PARTICIPANTS_OIDC_NAME=Example Agency"}
}

func (p *provider) signIn(s *server, claims map[string]any) (*browser, page) {
	p.mu.Lock()
	p.claims = claims
	p.mu.Unlock()
	b := s.browser()
	return b, b.get("/login/sso")
}

type claims = map[string]any

// AT-32: single sign-on lets in people an administrator has already added, and
// nobody else. The first sign-in ties the account to one identity.
func TestSingleSignOn(t *testing.T) {
	s := start(t)
	s.admin("standard").get("/login").ok().lacks("/login/sso")
	p := identityProvider(t)
	s = s.again(p.env()...)
	b := s.login("ada@example.org")
	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", "", "role", "researcher").ok()
	s.browser().get("/login").ok().has("Example Agency", "/login/sso")

	_, out := p.signIn(s, claims{"sub": "1", "email": "stranger@example.org", "email_verified": true})
	out.wants(422).lacks("Your studies")
	_, out = p.signIn(s, claims{"sub": "2", "email": "rae@example.org", "email_verified": false})
	out.wants(422)
	_, out = p.signIn(s, claims{"sub": "2", "email": "rae@example.org"})
	out.wants(422)
	_, out = p.signIn(s, claims{"sub": "2", "email": "rae@example.org", "email_verified": true, "aud": "another-app"})
	out.wants(422)
	_, out = p.signIn(s, claims{"sub": "2", "email": "rae@example.org", "email_verified": true, "nonce": "replayed"})
	out.wants(422)

	rae, out := p.signIn(s, claims{"sub": "2", "email": "rae@example.org", "email_verified": true})
	out.ok().has("Your studies")
	rae.get("/users").wants(403)
	// The same address from another identity is refused; a changed address on the same identity is not.
	_, out = p.signIn(s, claims{"sub": "3", "email": "rae@example.org", "email_verified": true})
	out.wants(422)
	_, out = p.signIn(s, claims{"sub": "2", "email": "rae.new@example.org", "email_verified": true})
	out.ok().has("Your studies")

	b.get("/audit").ok().has("signin.sso").lacks("stranger@")
	b.post("/users/2", "do", "disable").ok()
	rae.get("/").has("Sign in to")
	_, out = p.signIn(s, claims{"sub": "2", "email": "rae@example.org", "email_verified": true})
	out.wants(422)

	// A reply this browser never asked for is refused.
	s.browser().get("/login/sso/callback?code=x&state=y").wants(422)
}

// AT-33: an administrator decides who may still use a password, and whether
// the provider's own second step counts. Administrators always keep a way in.
func TestSignInRules(t *testing.T) {
	p := identityProvider(t)
	s := start(t, p.env()...)
	b := s.admin("government")
	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	v := s.browser()
	v.post("/login", "email", "rae@example.org", "password", password).wants(422).has("Example Agency")
	s.login("ada@example.org")
	b.post("/policy/controls", "password_sign_in", "everyone").ok()
	s.login("rae@example.org")

	b.post("/policy/controls", "mfa", "always").ok()
	rae := claims{"sub": "2", "email": "rae@example.org", "email_verified": true}
	_, out := p.signIn(s, rae)
	out.ok().has("second sign-in step")
	_, out = p.signIn(s, claims{"sub": "2", "email": "rae@example.org", "email_verified": true, "amr": []string{"pwd", "mfa"}})
	out.ok().has("Your studies")
	// Turning the control on takes the provider's word for it. Ada now needs a code for that, so use her provider sign-in.
	ada, out := p.signIn(s, claims{"sub": "9", "email": "ada@example.org", "email_verified": true, "amr": []string{"mfa"}})
	out.ok().has("Your studies")
	ada.post("/policy/controls", "sso_second_step", "on").ok()
	_, out = p.signIn(s, rae)
	out.ok().has("Your studies")
}

// translate fills in every text on a translation page with a marked copy.
func (b *browser) translate(path string, skip string) page {
	b.s.t.Helper()
	pg := b.get(path).ok()
	var pairs []string
	for _, part := range strings.Split(pg.body, `name="source" value="`)[1:] {
		src, _, _ := strings.Cut(part, `"`)
		src = html.UnescapeString(src)
		to := "[cy] " + src
		if src == skip {
			to = ""
		}
		pairs = append(pairs, "source", src, "text", to)
	}
	return b.post(path, pairs...).ok()
}

// AT-34: a page is offered in another language only when every word of it is
// translated, and consent keeps the language and the words the person saw.
func TestOtherLanguages(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	study := b.readyStudy("Kit study")
	screener := b.get(study + "/screener").find(`class="link mono">([^<]+)<`)
	v := s.browser()
	v.get(screener).ok().has(`<html lang="en-GB"`).lacks("Cymraeg")
	b.translate(study+"/languages/cy", "Never").has("1 still to translate")
	v.get(screener).ok().lacks("Cymraeg")
	v.get(screener + "?lang=cy").ok().has(`<html lang="en-GB"`)
	b.translate(study+"/languages/cy", "")
	v.get(screener).ok().has("Cymraeg")
	v.get(screener+"?lang=cy").ok().has(`<html lang="cy"`, "[cy] Kit study", "[cy] Weekly", `value="Weekly"`, "Eich enw").lacks("Your name", "Send my answers")
	v.post(screener+"?lang=cy", "name", "Wil", "email", "wil@example.org").wants(422).has(`<html lang="cy"`).lacks("Tick the box")
	q := v.get(screener).find(`name="(q\d+)"`)
	v.post(screener+"?lang=cy", "name", "Wil", "email", "wil@example.org", q, "Weekly", "ai", "yes", "agree", "on").ok().has(`<html lang="cy"`)
	b.get(study+"/people/1").ok().has("Weekly", "Cymraeg").lacks("[cy]")

	link := b.post(study + "/people/1/link").ok().find(`(http://[^<]+/p/[^<]+)<`)
	v.get(link).ok().has(`<html lang="cy"`, "[cy] I agree to take part")
	v.get(link+"?lang=en").ok().has(`<html lang="en-GB"`, "I agree to take part").lacks("[cy]")
	v.post(link+"/consent?lang=cy", "version", "1", "s1", "yes", "s2", "yes", "signature", "Wil").ok().has(`<html lang="cy"`)
	b.get("/participants/1/export").ok().has(`"language": "cy"`, "[cy] I agree to take part")

	// New wording has not been translated, so the page goes back to English until it is.
	b.post(study+"/consent", "title", "Taking part", "info", "What this research is for, revised.", "statement", "I agree to take part", "kind", "required").ok()
	v.get(link+"?lang=cy").ok().has(`<html lang="en-GB"`, "revised").lacks("[cy]")

	panel := b.post("/panels", "name", "Volunteers").ok().path
	b.post(panel, "name", "Volunteers", "privacy", "Kept for a year", "open", "on").ok()
	join := b.get(panel).find(`(http://[^<]+/join/[^<]+)<`)
	b.translate(panel+"/languages/cy", "")
	v.get(join+"?lang=cy").ok().has(`<html lang="cy"`, "[cy] Kept for a year")
	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	s.login("rae@example.org").get(study + "/languages/cy").wants(404)
}

// AT-35: an organisation can add its own checked language, and a file with
// gaps is not used.
func TestOwnLanguageFile(t *testing.T) {
	raw, err := exec.Command(program, "phrases").Output()
	if err != nil {
		t.Fatal(err)
	}
	out := string(raw)
	var f map[string]any
	if err := json.Unmarshal([]byte(out), &f); err != nil {
		t.Fatalf("phrases: %v\n%s", err, out)
	}
	words := f["words"].(map[string]any)
	if len(words) < 30 {
		t.Fatalf("only %d phrases", len(words))
	}
	dir := t.TempDir()
	os.Mkdir(filepath.Join(dir, "languages"), 0o700)
	write := func(code, name string) {
		f["code"], f["name"] = code, name
		b, _ := json.Marshal(f)
		os.WriteFile(filepath.Join(dir, "languages", code+".json"), b, 0o600)
	}
	for k := range words {
		words[k] = "«" + k + "»"
	}
	write("fr", "Français")
	words["Your name"] = ""
	write("de", "Deutsch")
	s := startIn(t, dir)
	b := s.admin("standard")
	study := b.readyStudy("Kit study")
	b.get(study+"/languages").ok().has("Français", "Cymraeg").lacks("Deutsch")
	if !strings.Contains(s.logs.String(), "de.json") {
		t.Error("the log does not say why a language file was left out")
	}
}

// AT-36: a survey is answered only by people who have agreed to take part, on
// their own page or with a researcher, and goes when they withdraw.
func TestSurveys(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	study := b.readyStudy("Diary")
	for _, n := range []string{"Ann Answers", "Nat Never"} {
		b.participant("name", n, "ai_ok", "yes")
	}
	b.post(study+"/people", "participant", "P-0001").ok()
	b.post(study+"/people", "participant", "P-0002").ok()
	survey := b.post(study+"/surveys", "title", "After each shift", "intro", "A few questions", "repeats", "on").ok().path
	b.post(survey+"/status", "status", "open").wants(422) // no questions yet
	b.post(survey+"/questions", "label", "How was it?", "kind", "single", "options", "Good\nBad", "required", "on").ok()
	b.post(survey+"/questions", "label", "Any health problem?", "kind", "text", "sensitive", "on").ok()
	b.get(study + "/screener").ok().lacks("How was it?")
	link := b.post(study + "/people/1/link").ok().find(`(http://[^<]+/p/[^<]+)<`)
	v := s.browser()
	form := link + "/survey/" + survey[strings.LastIndex(survey, "/")+1:]
	b.post(survey+"/status", "status", "open").ok()
	b.post(survey+"/questions", "label", "Too late", "kind", "text").wants(422)

	v.get(form).wants(404) // no consent yet
	v.get(link).ok().lacks("After each shift")
	v.post(link+"/consent", "version", "1", "s1", "yes", "s2", "yes", "signature", "Ann").ok()
	v.get(link).ok().has("After each shift")
	q := v.get(form).ok().find(`name="(q\d+)"`)
	v.post(form, q, "Awful").wants(422)
	v.post(form).wants(422).has("How was it?")
	health := v.get(form).find(`<textarea id="(q\d+)"`)
	v.post(form, q, "Good", health, "Sore back").ok()
	v.post(form, q, "Bad").ok()

	// With a researcher, for someone with no page of their own.
	b.post(survey+"/fill", "participant", "P-0002", q, "Good").wants(422)
	b.post(study+"/people/2/consent", "version", "1", "method", "spoken", "s1", "yes", "s2", "no", "signature", "Nat").ok()
	b.post(survey+"/fill", "participant", "P-0002", q, "Good").ok()
	b.get(survey).ok().has("3 answers", "Sore back", "P-0002")
	b.get(survey+".csv").ok().has("P-0001", "Sore back").lacks("Ann Answers")
	b.get("/participants/1/export").ok().has("Sore back")

	a := s.assistant(b.token())
	out := a.must("survey_answers", map[string]any{"study": "S-001"})
	if !strings.Contains(out, "Good") || strings.Contains(out, "Sore back") || strings.Contains(out, "P-0002") {
		t.Errorf("wrong answers for an assistant: %s", out)
	}
	b.post("/policy/controls", "ai_read_surveys", "off").ok()
	if out, failed := a.call("survey_answers", map[string]any{"study": "S-001"}); !failed {
		t.Errorf("answers were readable with the control off: %s", out)
	}
	if out := a.must("research_pack", map[string]any{"study": "S-001"}); strings.Contains(out, "After each shift") {
		t.Error("the research pack ignored the control")
	}

	b.post(survey+"/status", "status", "closed").ok()
	v.get(form).wants(404)
	v.post(link+"/withdraw", "confirm", "on").ok()
	b.get(survey).ok().has("1 answer").lacks("Sore back")
	b.post("/participants/2/erase", "confirm", "P-0002").ok()
	b.get(survey).ok().has("No answers yet")

	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	rae := s.login("rae@example.org")
	rae.get(survey).wants(404)
	rae.get(survey + ".csv").wants(404)
}
