package main

import (
	"crypto/subtle"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

//go:embed static
var staticFS embed.FS

//go:embed pages.html
var pagesHTML string

var tmpl = template.Must(template.New("").Parse(pagesHTML))

// UI is Team Link's own pages, for the person at this computer.
type UI struct {
	st          *Store
	kit         *Kit
	port        string // the office link's
	key         string // in the address that opens at start, so that other accounts on this computer cannot use these pages
	host, pages string
	quit        func()

	mu   sync.Mutex
	stop func() // set while sharing
	rt   http.RoundTripper
}

const keyCookie = "teamlink_key"

func (u *UI) handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "static")
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	page := func(p, name string) {
		mux.HandleFunc("GET "+p, func(w http.ResponseWriter, r *http.Request) { u.show(w, r, name, nil) })
	}
	page("/{$}", "home")
	page("/lead", "lead")
	page("/join", "join")
	act := func(p, back string, fn func(*http.Request) (string, error)) {
		mux.HandleFunc("POST "+p, func(w http.ResponseWriter, r *http.Request) {
			next, err := fn(r)
			if err != nil {
				u.show(w, r, back, err)
				return
			}
			http.Redirect(w, r, next, http.StatusSeeOther)
		})
	}
	act("/lead/start", "lead", u.start)
	act("/lead/stop", "lead", func(*http.Request) (string, error) { u.stopSharing(); return "/lead", nil })
	act("/lead/let", "lead", func(r *http.Request) (string, error) {
		return "/lead", u.st.change(func(s *State) error {
			for i := range s.Computers {
				if s.Computers[i].ID == r.PostFormValue("id") && time.Now().Before(s.Computers[i].Expires) {
					s.Computers[i].Let = true
				}
			}
			return nil
		})
	})
	act("/lead/remove", "lead", u.remove)
	mux.HandleFunc("POST /lead/invite", u.invite)
	act("/join", "join", u.join)
	act("/join/again", "join", func(*http.Request) (string, error) { return "/join", nil })
	act("/join/leave", "join", func(*http.Request) (string, error) {
		u.forget()
		return "/join", u.st.change(func(s *State) error { s.Joined = nil; return nil })
	})
	mux.HandleFunc("POST /quit", func(w http.ResponseWriter, r *http.Request) {
		v := view{Title: "Team Link is closed", Error: "You can close this page and the Team Link window.", Last: true}
		u.write(w, http.StatusOK, "problem", v)
		time.AfterFunc(300*time.Millisecond, u.quit)
	})
	return local(u.host, http.NewCrossOriginProtection().Handler(u.guard(mux)))
}

func (u *UI) guard(next http.Handler) http.Handler {
	same := func(s string) bool { return subtle.ConstantTimeCompare([]byte(s), []byte(u.key)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers(w)
		if strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		if k := r.URL.Query().Get("key"); k != "" && same(k) {
			http.SetCookie(w, &http.Cookie{Name: keyCookie, Value: u.key, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if c, err := r.Cookie(keyCookie); err != nil || !same(c.Value) {
			problem(w, http.StatusForbidden, "Open Team Link again", "Use the address shown in the Team Link window. It changes each time Team Link starts.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func headers(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; font-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")
}

type view struct {
	Title, Error, Version string
	S                     State
	Sharing               bool
	KitOpen, KitReady     bool
	Waiting, In           []Computer
	Code, For             string
	Folder                string
	Check, Pages          string
	Let, Reached, Last    bool
	Address, Rule, Port   string
	Posted                map[string]string
}

func (u *UI) show(w http.ResponseWriter, r *http.Request, name string, problem error) {
	v := view{Port: u.port, Title: map[string]string{"home": "Share the kit with your team", "lead": "Share your kit", "join": "Join your team's kit"}[name],
		S: u.st.get(), Version: version, Pages: "http://" + u.pages + "/", Posted: map[string]string{}}
	status := http.StatusOK
	if problem != nil {
		v.Error, status = problem.Error(), http.StatusUnprocessableEntity
		for _, k := range []string{"route", "folder", "name", "code"} {
			v.Posted[k] = r.PostFormValue(k)
		}
	}
	if v.Folder = v.Posted["folder"]; v.Folder == "" {
		v.Folder = v.S.Folder
	}
	u.mu.Lock()
	v.Sharing = u.stop != nil
	u.mu.Unlock()
	switch name {
	case "lead":
		v.KitOpen, v.KitReady = u.kit.ready()
		for _, c := range v.S.Computers {
			if c.Let {
				v.In = append(v.In, c)
			} else if time.Now().Before(c.Expires) {
				v.Waiting = append(v.Waiting, c)
			}
		}
		v.Address = strings.Join(addresses(u.port), ", ")
		v.Rule = u.rule()
	case "join":
		if v.S.Joined != nil {
			v.Check = v.S.check()
			v.Let, v.Reached = u.standing()
		}
	}
	u.write(w, status, name, v)
}

func (u *UI) write(w http.ResponseWriter, status int, name string, v view) {
	var b strings.Builder
	if err := tmpl.ExecuteTemplate(&b, name, v); err != nil {
		log.Print(err)
		http.Error(w, "Something went wrong", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write([]byte(b.String()))
}

// rule is the firewall rule to ask IT for, as they would type it.
func (u *UI) rule() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return `New-NetFirewallRule -DisplayName "Team Link" -Direction Inbound -Action Allow -Protocol TCP -LocalPort ` + u.port + ` -Profile Domain,Private -Program "` + exe + `"`
}

func (u *UI) start(r *http.Request) (string, error) {
	route, folder := r.PostFormValue("route"), strings.Trim(strings.TrimSpace(r.PostFormValue("folder")), `"`)
	if open, ready := u.kit.ready(); !open || !ready {
		return "", errors.New("Open Research Participants on this computer and create your own account first.")
	}
	s := u.st.get()
	if len(s.Computers) > 0 && s.Route != "" && s.Route != route {
		return "", errors.New("The computers you have let in use the other route. Remove them first, then give each one a new code.")
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.stop != nil {
		return "/lead", nil
	}
	var stop func()
	var err error
	switch route {
	case "office":
		// Listening is what makes Windows ask about its firewall, so not before they say so.
		if r.PostFormValue("allowed") != "on" {
			return "", errors.New("Confirm that this computer may accept connections. Starting without that can make Windows block Team Link.")
		}
		if stop, err = shareOffice(u.st, u.kit, u.port); err != nil {
			log.Print(err)
			return "", errors.New("Could not open port " + u.port + " on this computer. Another program may be using it.")
		}
	case "drive":
		if !filepath.IsAbs(folder) {
			return "", errors.New(`Enter the whole path of a folder on the shared drive, such as S:\Research or /Volumes/Research.`)
		}
		if stop, err = shareDrive(u.st, u.kit, folder); err != nil {
			log.Print(err)
			return "", errors.New("Team Link cannot write to that folder. Check the path, and that you may add files there.")
		}
	default:
		return "", errors.New("Choose how your colleagues will connect.")
	}
	u.stop = stop
	return "/lead", u.st.change(func(s *State) error {
		s.Route, s.Folder = route, folder
		s.Invites = nil
		return nil
	})
}

func (u *UI) stopSharing() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.stop != nil {
		u.stop()
		u.stop = nil
	}
}

func (u *UI) invite(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimSpace(r.PostFormValue("name"))
	u.mu.Lock()
	sharing := u.stop != nil
	u.mu.Unlock()
	if !sharing || name == "" || len(name) > 80 {
		u.show(w, r, "lead", errors.New("Start sharing, and say whose computer this is for."))
		return
	}
	s := u.st.get()
	c := Code{V: 1, Route: s.Route, ID: newID(), Secret: random(32)}
	if s.Route == "office" {
		c.At, c.Office = addresses(u.port), fingerprint(s.Me.Cert)
	} else {
		c.Drive = s.Me.drivePublic()
	}
	if err := u.st.change(func(s *State) error {
		s.Invites = append(s.Invites, Invite{ID: c.ID, Name: name, Secret: c.Secret, Expires: time.Now().Add(inviteFor)})
		return nil
	}); err != nil {
		u.show(w, r, "lead", err)
		return
	}
	if s.Route == "drive" && !waitForFolder(s.Folder, c.ID) {
		u.show(w, r, "lead", errors.New("Team Link could not get the shared folder ready. Check that the drive is connected."))
		return
	}
	u.write(w, http.StatusOK, "code", view{Title: "Join code for " + name, S: s, Version: version, Code: c.String(), For: name, Folder: s.Folder})
}

// waitForFolder makes sure a colleague never looks for a folder before it is there.
func waitForFolder(folder, id string) bool {
	for range 50 {
		if _, err := os.Stat(filepath.Join(folder, driveFolder, id, "hello")); err == nil {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func (u *UI) remove(r *http.Request) (string, error) {
	id := r.PostFormValue("id")
	s := u.st.get()
	if _, ok := s.computer(func(c Computer) bool { return c.ID == id }); !ok {
		return "/lead", nil
	}
	err := u.st.change(func(s *State) error {
		var keep []Computer
		for _, c := range s.Computers {
			if c.ID != id {
				keep = append(keep, c)
			}
		}
		s.Computers = keep
		return nil
	})
	if err == nil && s.Route == "drive" && isID(id) {
		if root, err := openDrive(s.Folder, false); err == nil {
			time.Sleep(500 * time.Millisecond) // let its last request finish
			root.RemoveAll(id)
			root.Close()
		}
	}
	return "/lead", err
}

func (u *UI) join(r *http.Request) (string, error) {
	c, err := readCode(r.PostFormValue("code"))
	if err != nil {
		return "", err
	}
	folder := strings.Trim(strings.TrimSpace(r.PostFormValue("folder")), `"`)
	if c.Route == "drive" && !filepath.IsAbs(folder) {
		return "", errors.New("This code is for a shared drive. Enter the folder as you see it on this computer.")
	}
	if err := u.st.useCode(c, folder); err != nil {
		return "", errors.New(upper(err.Error()))
	}
	u.forget()
	return "/join", nil
}

func upper(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

func (u *UI) forget() {
	u.mu.Lock()
	u.rt = nil
	u.mu.Unlock()
}

func (u *UI) route() (http.RoundTripper, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.rt == nil {
		rt, err := u.st.route()
		if err != nil {
			return nil, err
		}
		u.rt = rt
	}
	return u.rt, nil
}

// standing asks the lead's app whether this computer has been let in.
func (u *UI) standing() (let, reached bool) {
	rt, err := u.route()
	if err != nil {
		return false, errors.Is(err, errRefused)
	}
	a, err := ask(rt, joinAsk{})
	return a.Let, err == nil || errors.Is(err, errRefused)
}

func problemPage(title, text string) string {
	var b strings.Builder
	tmpl.ExecuteTemplate(&b, "problem", view{Title: title, Error: text, Version: version})
	return b.String()
}

func problem(w http.ResponseWriter, status int, title, text string) {
	headers(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write([]byte(problemPage(title, text)))
}
