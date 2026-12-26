package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"strings"
	"time"
)

const (
	kitCookie = "participants_session"
	maxBody   = 25 << 20
	joinPath  = "/team-link/join"
	inviteFor = time.Hour
)

type joinAsk struct {
	Invite string
	Secret []byte
	Drive  []byte `json:",omitempty"`
}

type joinAnswer struct {
	ID  string
	Let bool
}

var errRefused = errors.New("refused")

// join uses up an invite and keeps the computer waiting until the lead lets it in.
func (st *Store) join(ask joinAsk, office string) (joinAnswer, error) {
	var out joinAnswer
	err := st.change(func(s *State) error {
		for i, v := range s.Invites {
			if v.ID != ask.Invite || time.Now().After(v.Expires) || subtle.ConstantTimeCompare(v.Secret, ask.Secret) != 1 {
				continue
			}
			c := Computer{ID: v.ID, Name: v.Name, Office: office, Drive: ask.Drive, Check: checkNumber(v.Secret, office, ask.Drive), Added: time.Now(), Expires: time.Now().Add(inviteFor)}
			s.Computers = append(s.Computers, c)
			s.Invites = append(s.Invites[:i], s.Invites[i+1:]...)
			out = joinAnswer{ID: c.ID}
			return nil
		}
		return errRefused
	})
	return out, err
}

func (s State) computer(match func(Computer) bool) (Computer, bool) {
	for _, c := range s.Computers {
		if match(c) && (c.Let || time.Now().Before(c.Expires)) {
			return c, true
		}
	}
	return Computer{}, false
}

// Kit is the way into the unchanged kit on this computer. Everything that comes
// through it comes from a computer the lead has let in.
type Kit struct {
	url   *url.URL
	proxy *httputil.ReverseProxy
}

func newKit(address string) (*Kit, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" || !loopback(u.Host) {
		return nil, errors.New("the kit's address must be on this computer, such as http://127.0.0.1:8321")
	}
	k := &Kit{url: u}
	k.proxy = &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(u)
			r.Out.Host = u.Host
			// The kit refuses assistants on other computers, and this is how it knows.
			r.Out.Header.Set("X-Forwarded-For", "team-link")
			// The colleague's own Team Link has already refused other sites.
			r.Out.Header.Del("Origin")
			r.Out.Header.Del("Sec-Fetch-Site")
		},
		ModifyResponse: k.checkSignIn,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("the kit did not answer: %v", err)
			problem(w, http.StatusBadGateway, "The kit is closed", "Team Link is open on the lead's computer, but Research Participants is not. Ask the lead to open it, then try again.")
		},
	}
	return k, nil
}

// closed lists the parts of the kit that are only for someone at the lead's
// computer, and the connector for assistants.
func closed(p string) bool {
	p = strings.ToLower(path.Clean("/" + p))
	for _, x := range []string{"/mcp", "/setup", "/login/new", "/login/unlock", "/login/sso"} {
		if p == x || strings.HasPrefix(p, x+"/") {
			return true
		}
	}
	return false
}

func (k *Kit) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if closed(r.URL.Path) {
		problem(w, http.StatusForbidden, "Not over Team Link", "This part of the kit opens only on the lead's own computer.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	k.proxy.ServeHTTP(w, r)
}

// checkSignIn refuses a sign-in that did not need a second step. The kit thinks
// everyone is on the lead's computer, so by default it would not ask for one.
func (k *Kit) checkSignIn(res *http.Response) error {
	for _, c := range res.Cookies() {
		if c.Name != kitCookie || c.Value == "" {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		to, err := k.visit(ctx, http.MethodGet, "/", c.Value)
		if err == nil && to == "/login/code" {
			return nil
		}
		k.visit(ctx, http.MethodPost, "/logout", c.Value)
		res.Body.Close()
		res.StatusCode, res.Status = http.StatusForbidden, ""
		res.Header = http.Header{"Content-Type": {"text/html; charset=utf-8"}, "Cache-Control": {"no-store"}}
		body := problemPage("Ask the lead to change one setting", "The kit did not ask you for a second sign-in step, so Team Link has signed you out. In the kit, the lead opens Settings, then Data and AI controls, and sets “Second sign-in step” to Always. Then sign in again.")
		res.Body, res.ContentLength = io.NopCloser(strings.NewReader(body)), int64(len(body))
		return nil
	}
	return nil
}

var noFollow = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func (k *Kit) visit(ctx context.Context, method, path, session string) (string, error) {
	r, err := http.NewRequestWithContext(ctx, method, k.url.String()+path, nil)
	if err != nil {
		return "", err
	}
	if session != "" {
		r.AddCookie(&http.Cookie{Name: kitCookie, Value: session})
	}
	res, err := noFollow.Do(r)
	if err != nil {
		return "", err
	}
	res.Body.Close()
	return res.Header.Get("Location"), nil
}

// ready says whether the kit is open, and whether it has its first account.
func (k *Kit) ready() (open, setUp bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r, _ := http.NewRequestWithContext(ctx, http.MethodGet, k.url.String()+"/healthz", nil)
	res, err := noFollow.Do(r)
	if err != nil {
		return false, false
	}
	res.Body.Close()
	to, err := k.visit(ctx, http.MethodGet, "/login", "")
	return res.StatusCode == http.StatusOK, err == nil && to != "/setup"
}

// door is what one computer meets, whichever route it came by. find is asked
// each time, so a computer that is removed is shut out at once.
func door(st *Store, kit http.Handler, find func() (Computer, bool), office string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, known := find()
		if r.URL.Path == joinPath && r.Method == http.MethodPost {
			var ask joinAsk
			if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&ask); err != nil {
				http.Error(w, "refused", http.StatusForbidden)
				return
			}
			var out joinAnswer
			var err error
			if known {
				out = joinAnswer{ID: c.ID, Let: c.Let}
			} else if out, err = st.join(ask, office); err != nil {
				http.Error(w, "refused", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(out)
			return
		}
		if !known || !c.Let {
			http.Error(w, "refused", http.StatusForbidden)
			return
		}
		kit.ServeHTTP(w, r)
	})
}
