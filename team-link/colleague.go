package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

// Cookies are shared by every port on a computer. Another name keeps a
// colleague's sign-in here apart from a kit of their own.
const ownCookie = "teamlink_session"

func (st *Store) route() (http.RoundTripper, error) {
	s := st.get()
	if s.Joined == nil {
		return nil, errors.New("not joined")
	}
	j := *s.Joined
	if j.Code.Route == "office" {
		return officeRoute(s.Me, j.Code)
	}
	keys, err := sharedPair(s.Me.Drive, j.Code.Drive, j.ID)
	if err != nil {
		return nil, err
	}
	return newDriveRoute(j.Folder, j.ID, keys)
}

func ask(rt http.RoundTripper, a joinAsk) (joinAnswer, error) {
	var out joinAnswer
	b, _ := json.Marshal(a)
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	r, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://team-link"+joinPath, bytes.NewReader(b))
	res, err := rt.RoundTrip(r)
	if err != nil {
		return out, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return out, errRefused
	}
	return out, json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&out)
}

// useCode asks to join with a new code.
func (st *Store) useCode(c Code, folder string) error {
	me := st.get().Me
	a := joinAsk{Invite: c.ID, Secret: c.Secret}
	var rt http.RoundTripper
	var err error
	if c.Route == "office" {
		rt, err = officeRoute(me, c)
	} else {
		a.Drive = me.drivePublic()
		var keys pair
		if keys, err = newPair(c.Secret, "join/"+c.ID); err == nil {
			rt, err = newDriveRoute(folder, c.ID, keys)
		}
	}
	if errors.Is(err, errRefused) {
		return errors.New("There is no place for this computer in that folder. The code may have been used or be more than an hour old, or this may not be the lead's folder.")
	}
	if err != nil {
		return err
	}
	out, err := ask(rt, a)
	if errors.Is(err, errRefused) {
		return errors.New("The lead's app did not accept this code. It may have been used, or be more than an hour old. Ask for a new one.")
	}
	if err != nil {
		log.Printf("joining: %v", err)
		return errors.New("Could not reach the lead's Team Link. Check that it is open and sharing, and that you are on the same network or drive.")
	}
	return st.change(func(s *State) error { s.Joined = &Joined{Code: c, Folder: folder, ID: out.ID}; return nil })
}

func (s State) check() string {
	c := s.Joined.Code
	if c.Route == "office" {
		return checkNumber(c.Secret, fingerprint(s.Me.Cert), nil)
	}
	return checkNumber(c.Secret, "", s.Me.drivePublic())
}

// pages shows the lead's kit on this computer only.
func pages(host string, route func() (http.RoundTripper, error)) http.Handler {
	p := &httputil.ReverseProxy{
		Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			rt, err := route()
			if err != nil {
				return nil, err
			}
			return rt.RoundTrip(r)
		}),
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(&url.URL{Scheme: "https", Host: "team-link"})
			r.Out.Host = "team-link"
			r.Out.Header.Del("Cookie")
			if c, err := r.In.Cookie(ownCookie); err == nil {
				r.Out.AddCookie(&http.Cookie{Name: kitCookie, Value: c.Value})
			}
		},
		ModifyResponse: func(r *http.Response) error {
			for i, c := range r.Header["Set-Cookie"] {
				r.Header["Set-Cookie"][i] = strings.Replace(c, kitCookie+"=", ownCookie+"=", 1)
			}
			if r.StatusCode == http.StatusForbidden && !strings.HasPrefix(r.Header.Get("Content-Type"), "text/html") {
				return errRefused
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			if errors.Is(err, errRefused) {
				problem(w, http.StatusForbidden, "This computer has not been let in", "The lead has not let this computer in yet, or has removed it. Ask them to look at their Team Link.")
				return
			}
			log.Printf("the lead's computer did not answer: %v", err)
			more := "Check that the lead's computer is on, and that Team Link and the kit are open there. Then try again."
			if r.Method == http.MethodPost {
				more = "What you just sent may or may not have been saved. Check before you enter it again. " + more
			}
			problem(w, http.StatusBadGateway, "The lead's computer is not answering", more)
		},
	}
	return local(host, http.NewCrossOriginProtection().Handler(p))
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// local answers only to this computer's own name, so another site cannot reach it.
func local(host string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			http.Error(w, "Open http://"+host+" instead.", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}
