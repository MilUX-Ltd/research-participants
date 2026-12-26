// Package web serves the pages people use. It holds no rules of its own: every
// permission and policy check is in package core.
package web

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"rsc.io/qr"

	"github.com/milux-ltd/research-participants/internal/core"
	"github.com/milux-ltd/research-participants/internal/lang"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

type Server struct {
	App        *core.App
	MCP        http.Handler
	SetupCode  string // asked for at setup when other computers can reach the server
	TrustProxy bool
	MacApp     bool // the Mac app is showing the pages
	Version    string
	pages      map[string]*template.Template
	limits     limiter
}

const cookieName = "participants_session"

// ctx is one request, once we know who is asking.
type ctx struct {
	context.Context
	s      *Server
	w      http.ResponseWriter
	r      *http.Request
	user   core.User
	who    core.Actor
	policy core.Policy
	token  string

	// What a participant is reading. Staff pages stay in English.
	lang  *lang.Language
	words map[string]string // the study's or panel's own translations
	langs []*lang.Language  // what this page is offered in, if more than English
	base  string            // where the language links lead
}

// offer picks the language for a page participants see: the one in the address,
// or else the one they last used. A language is offered only when the whole
// page has been translated.
func (c *ctx) offer(owner, base, last string, page core.Part) (map[string]map[string]string, error) {
	have, err := c.s.App.Offered(c, owner, page)
	if err != nil {
		return nil, err
	}
	c.base, c.lang, c.langs, c.words = base, lang.English, nil, nil
	want := last
	if q := c.r.URL.Query().Get("lang"); q != "" {
		want = q
	}
	for _, l := range c.s.App.Langs.Others() {
		if have[l.Code] == nil {
			continue
		}
		if c.langs == nil {
			c.langs = []*lang.Language{lang.English}
		}
		c.langs = append(c.langs, l)
		if l.Code == want {
			c.lang, c.words = l, have[l.Code]
		}
	}
	return have, nil
}

// keep adds a language chosen in the address to the next address.
func (c *ctx) keep(q string) string {
	l := c.r.URL.Query().Get("lang")
	if l == "" {
		return q
	}
	if q == "" {
		return "?lang=" + url.QueryEscape(l)
	}
	return q + "&lang=" + url.QueryEscape(l)
}

func (c *ctx) id(name string) int64 {
	n, _ := strconv.ParseInt(c.r.PathValue(name), 10, 64)
	return n
}
func (c *ctx) form(name string) string { return c.r.PostFormValue(name) }
func (c *ctx) num(name string) int {
	n, err := strconv.Atoi(strings.TrimSpace(c.form(name)))
	if err != nil {
		return 0
	}
	return n
}

// view is what every template receives.
type view struct {
	Title   string
	User    core.User
	Admin   bool
	Policy  core.Policy
	Waiting int64
	Error   string
	Done    string
	Tab     string
	Section string // the part of the site, for the main navigation
	Version string
	D       map[string]any
	posted  url.Values
	L       *lang.Language
	Langs   []*lang.Language
	Base    string
	own     map[string]string
	zone    *time.Location
}

// T gives one of the kit's own phrases in the reader's language.
func (v view) T(s string) string { return v.L.T(s) }

// C gives wording that belongs to a study or panel in the reader's language.
func (v view) C(s string) string {
	if t := v.own[s]; t != "" {
		return t
	}
	return s
}

// Foreign marks wording that is still in English on a page in another language.
func (v view) Foreign(s string) template.HTMLAttr {
	if v.L.Code != "en" && v.own[s] == "" {
		return ` lang="en-GB" dir="ltr"`
	}
	return ""
}

func (v view) When(t string) string {
	at, err := time.Parse(time.RFC3339, t)
	if err != nil {
		return ""
	}
	return v.L.When(at.In(v.zone))
}

// F gives a field's value: what was just posted if the form is being shown
// again after a mistake, or else the default.
func (v view) F(name string, def any) string {
	if v.Error != "" && v.posted.Has(name) {
		return v.posted.Get(name)
	}
	return fmt.Sprint(def)
}

type pageFunc func(*ctx) (name, title string, data map[string]any, err error)
type actionFunc func(*ctx) (next string, err error)

func (s *Server) load() error {
	s.pages = map[string]*template.Template{}
	funcs := template.FuncMap{
		"when":  func(t string) string { return s.format(t, "2 January 2006 at 15:04") },
		"day":   func(t string) string { return s.format(t, "2 January 2006") },
		"words": func(t string) string { return upperFirst(core.Words(t)) },
		"choice": func(v string) string {
			switch v {
			case core.Approve:
				return "Needs approval"
			case core.Allow:
				return "Allowed"
			case "network":
				return "When networked"
			case "administrators":
				return "Administrators only"
			}
			return upperFirst(v)
		},
		"langname": func(code string) string { return s.App.Langs.Get(code).Name },
		"pref":     core.ParticipantRef,
		"sref":     core.StudyRef,
		"qr":       qrSVG,
		"lines":    func(t string) []string { return strings.Split(t, "\n") },
		"add":      func(a, b int) int { return a + b },
		"list":     func(v ...string) []string { return v },
		"has":      func(v []string, x string) bool { return slices.Contains(v, x) },
		"map": func(kv ...any) map[string]any {
			m := map[string]any{}
			for i := 0; i+1 < len(kv); i += 2 {
				m[kv[i].(string)] = kv[i+1]
			}
			return m
		},
	}
	names, err := fs.Glob(templateFS, "templates/*.html")
	if err != nil {
		return err
	}
	for _, n := range names {
		if n == "templates/layout.html" {
			continue
		}
		t, err := template.New("").Funcs(funcs).ParseFS(templateFS, "templates/layout.html", n)
		if err != nil {
			return err
		}
		s.pages[strings.TrimSuffix(strings.TrimPrefix(n, "templates/"), ".html")] = t
	}
	return nil
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (s *Server) format(t, layout string) string {
	v, err := time.Parse(time.RFC3339, t)
	if err != nil {
		return ""
	}
	return v.In(s.App.Zone).Format(layout)
}

// qrSVG draws a code as inline SVG, so that no image or script has to be fetched.
func qrSVG(text string) template.HTML {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return ""
	}
	var b strings.Builder
	n := code.Size + 8
	fmt.Fprintf(&b, `<svg class="qr" viewBox="0 0 %d %d" role="img" aria-label="QR code"><path fill="#fff" d="M0 0h%dv%dH0z"/><path d="`, n, n, n, n)
	for y := range code.Size {
		for x := range code.Size {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+4, y+4)
			}
		}
	}
	b.WriteString(`"/></svg>`)
	return template.HTML(b.String())
}

func (s *Server) render(c *ctx, status int, name, title string, data map[string]any, problem string) {
	v := view{Title: title, User: c.user, Admin: c.who.Admin(), Policy: c.policy, Error: problem, Version: s.Version, Section: strings.Split(c.r.URL.Path+"/", "/")[1], D: data, posted: c.r.PostForm,
		L: c.lang, Langs: c.langs, Base: c.base, own: c.words, zone: s.App.Zone}
	v.Title = v.T(v.C(title))
	if problem != "" {
		v.Error = v.L.Problem(problem, c.words)
	}
	if problem == "" {
		v.Done = v.T(doneText[c.r.URL.Query().Get("done")])
	}
	if tab, ok := data["Tab"].(string); ok {
		v.Tab = tab
	}
	if c.user.ID != 0 {
		var err error
		if v.Waiting, err = s.App.WaitingCount(c, c.who); err != nil {
			log.Printf("counting suggestions: %v", err)
		}
	}
	layout := "layout"
	if _, plain := data["Plain"]; plain || c.user.ID == 0 {
		layout = "plain"
	}
	var b strings.Builder
	if err := s.pages[name].ExecuteTemplate(&b, layout, v); err != nil {
		log.Printf("template %s: %v", name, err)
		http.Error(c.w, "Something went wrong", http.StatusInternalServerError)
		return
	}
	c.w.Header().Set("Content-Type", "text/html; charset=utf-8")
	c.w.WriteHeader(status)
	c.w.Write([]byte(b.String()))
}

var doneText = map[string]string{
	"saved": "Saved.", "added": "Added.", "removed": "Removed.", "sent": "Sent.", "erased": "Erased. This cannot be undone.",
	"approved": "Approved, and the change has been made.", "rejected": "Turned down. Nothing changed.", "withdrawn": "Withdrawn.",
	"copied": "Copied as a draft. Check the consent form, and record new ethics and gatekeeper decisions.", "requested": "Recorded. An administrator can see it under Data requests.",
	"agreed": "Your answers are saved.", "booked": "Your session is booked.",
}

func (s *Server) fail(c *ctx, err error) {
	status, msg := http.StatusInternalServerError, "Something went wrong. The details are in this server's log."
	var ue core.UserErr
	switch {
	case errors.As(err, &ue):
		status, msg = http.StatusUnprocessableEntity, ue.Error()
	case errors.Is(err, core.ErrNotFound):
		status, msg = http.StatusNotFound, "There is nothing here. It may have been removed, or you may not have access to it."
	case errors.Is(err, core.ErrForbidden):
		status, msg = http.StatusForbidden, "You do not have permission to do that. An administrator can help."
	default:
		log.Printf("%s %s: %v", c.r.Method, c.r.Pattern, err)
	}
	s.render(c, status, "error", "Sorry", nil, msg)
}

// session reads the cookie. It returns false once it has sent the visitor elsewhere.
func (s *Server) session(c *ctx) bool {
	cookie, err := c.r.Cookie(cookieName)
	var sess core.WebSession
	if err == nil {
		c.token = cookie.Value
		sess, err = s.App.Session(c, cookie.Value)
	}
	if err != nil {
		if needs, e := s.App.NeedsSetup(c); e == nil && needs {
			http.Redirect(c.w, c.r, "/setup", http.StatusSeeOther)
			return false
		}
		http.Redirect(c.w, c.r, "/login", http.StatusSeeOther)
		return false
	}
	if !sess.MFADone && (sess.User.TOTPOn || s.App.MFARequired(c.policy)) && c.r.URL.Path != "/login/code" && c.r.URL.Path != "/logout" {
		http.Redirect(c.w, c.r, "/login/code", http.StatusSeeOther)
		return false
	}
	c.user, c.who = sess.User, sess.User.Actor(core.ViaWeb)
	return true
}

func (s *Server) begin(w http.ResponseWriter, r *http.Request, public bool) *ctx {
	c := &ctx{Context: r.Context(), s: s, w: w, r: r, lang: lang.English}
	var err error
	if c.policy, err = s.App.Policy(c); err != nil {
		s.fail(c, err)
		return nil
	}
	if r.Method == http.MethodPost {
		limit := int64(1 << 20)
		if r.Pattern == "POST /participants/import" {
			limit = 20 << 20
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if err := r.ParseMultipartForm(1 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
			s.fail(c, core.UserErr("That form was too large or could not be read"))
			return nil
		}
		if public && !s.limits.allow(s.clientIP(r)) {
			http.Error(w, "Too many attempts. Wait a minute and try again.", http.StatusTooManyRequests)
			return nil
		}
	}
	if !public && !s.session(c) {
		return nil
	}
	return c
}

func (s *Server) page(mux *http.ServeMux, pattern string, public bool, fn pageFunc) {
	mux.HandleFunc("GET "+pattern, func(w http.ResponseWriter, r *http.Request) {
		c := s.begin(w, r, public)
		if c == nil {
			return
		}
		name, title, data, err := fn(c)
		if err != nil {
			s.fail(c, err)
			return
		}
		if name != "" {
			s.render(c, http.StatusOK, name, title, data, "")
		}
	})
}

// action handles a form. After a mistake the person can fix, it shows the page
// the form came from again with their answers kept.
func (s *Server) action(mux *http.ServeMux, pattern string, public bool, fn actionFunc, back pageFunc) {
	mux.HandleFunc("POST "+pattern, func(w http.ResponseWriter, r *http.Request) {
		c := s.begin(w, r, public)
		if c == nil {
			return
		}
		next, err := fn(c)
		var ue core.UserErr
		if errors.As(err, &ue) && back != nil {
			if name, title, data, perr := back(c); perr == nil && name != "" {
				s.render(c, http.StatusUnprocessableEntity, name, title, data, ue.Error())
				return
			}
		}
		if err != nil {
			s.fail(c, err)
			return
		}
		if next != "" {
			http.Redirect(w, r, next, http.StatusSeeOther)
		}
	})
}

// limiter allows each address a fixed number of attempts a minute.
type limiter struct {
	mu     sync.Mutex
	window int64
	hits   map[string]int
}

const attemptsPerMinute = 30

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if w := time.Now().Unix() / 60; w != l.window || l.hits == nil {
		l.window, l.hits = w, map[string]int{}
	}
	l.hits[key]++
	return l.hits[key] <= attemptsPerMinute
}

func (s *Server) clientIP(r *http.Request) string {
	if s.TrustProxy {
		// The last entry is the one our own proxy added.
		parts := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
			return ip
		}
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

func loopbackHost(hostport string) bool {
	h := hostport
	if x, _, err := net.SplitHostPort(hostport); err == nil {
		h = x
	}
	h = strings.Trim(h, "[]")
	ip := net.ParseIP(h)
	return h == "localhost" || ip != nil && ip.IsLoopback()
}

// Local says whether a request came from a program on this computer. Anything
// passed on by a proxy counts as remote.
func Local(r *http.Request) bool {
	for _, h := range []string{"Forwarded", "X-Forwarded-For", "X-Real-Ip", "Via"} {
		if r.Header.Get(h) != "" {
			return false
		}
	}
	return loopbackHost(r.RemoteAddr) && loopbackHost(r.Host)
}

func (s *Server) protect(next http.Handler) http.Handler {
	public, _ := url.Parse(s.App.URL)
	https := public != nil && public.Scheme == "https"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Unknown host names are refused, which stops DNS rebinding.
		if r.URL.Path != "/healthz" && !loopbackHost(r.Host) && (public == nil || !strings.EqualFold(r.Host, public.Host)) {
			http.Error(w, "This server does not answer to that name. Set PARTICIPANTS_URL to the address people use.", http.StatusMisdirectedRequest)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; font-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("X-Robots-Tag", "noindex, nofollow")
		if https {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		if !strings.HasPrefix(r.URL.Path, "/static/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) setCookie(c *ctx, token string) {
	age := 12 * 60 * 60
	if token == "" {
		age = -1
	}
	http.SetCookie(c.w, &http.Cookie{Name: cookieName, Value: token, Path: "/", MaxAge: age, HttpOnly: true,
		Secure: strings.HasPrefix(s.App.URL, "https://"), SameSite: http.SameSiteLaxMode})
}

func (s *Server) Handler() (http.Handler, error) {
	if err := s.load(); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.App.DB.PingContext(r.Context()); err != nil {
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintln(w, "ok")
	})
	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		return nil, err
	}
	files := http.StripPrefix("/static/", http.FileServerFS(static))
	mux.HandleFunc("GET /static/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "max-age=3600")
		files.ServeHTTP(w, r)
	})
	mux.Handle("/mcp", s.MCP)
	s.routes(mux)
	return s.protect(http.NewCrossOriginProtection().Handler(mux)), nil
}
