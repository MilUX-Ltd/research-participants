package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"os"
	"strings"
	"sync"
	"time"
)

// The drive route. Each colleague's computer has a folder of its own on a
// shared drive, named by its random ID:
//
//	hello           written by the lead: which run of the app is answering
//	bell            written by the colleague: the IDs of the newest requests
//	<id>.ask        one request, sealed
//	<id>.answer     its answer, sealed
//
// Windows may remember for some seconds that a file was missing, or what a
// folder held. So nobody looks for a file before it exists or lists a folder:
// the bell and each answer are made first, held open, and then read again.
const (
	driveFolder = "Team Link"
	bellSize    = 32
	drivePoll   = 100 * time.Millisecond
	driveWait   = 30 * time.Second
)

var errNoAnswer = errors.New("no answer")

type pair struct{ ask, answer cipher.AEAD }

func newPair(secret []byte, info string) (pair, error) {
	var p pair
	for _, x := range []struct {
		to   *cipher.AEAD
		name string
	}{{&p.ask, "ask"}, {&p.answer, "answer"}} {
		k, err := hkdf.Key(sha256.New, secret, nil, "team-link/v1/"+x.name+"/"+info, 32)
		if err != nil {
			return p, err
		}
		b, err := aes.NewCipher(k)
		if err != nil {
			return p, err
		}
		if *x.to, err = cipher.NewGCM(b); err != nil {
			return p, err
		}
	}
	return p, nil
}

// sharedPair makes the keys two computers share, from one's private and the
// other's public key. The join code alone cannot make them.
func sharedPair(private, public []byte, id string) (pair, error) {
	k, err := ecdh.X25519().NewPrivateKey(private)
	if err != nil {
		return pair{}, err
	}
	p, err := ecdh.X25519().NewPublicKey(public)
	if err != nil {
		return pair{}, err
	}
	s, err := k.ECDH(p)
	if err != nil {
		return pair{}, err
	}
	return newPair(s, "computer/"+id)
}

func seal(a cipher.AEAD, about string, b []byte) []byte {
	n := random(a.NonceSize())
	return a.Seal(n, n, b, []byte(about))
}

func unseal(a cipher.AEAD, about string, b []byte) ([]byte, error) {
	if len(b) < a.NonceSize() {
		return nil, errNoAnswer
	}
	return a.Open(nil, b[:a.NonceSize()], b[a.NonceSize():], []byte(about))
}

func openDrive(folder string, create bool) (*os.Root, error) {
	top, err := os.OpenRoot(folder)
	if err != nil {
		return nil, err
	}
	defer top.Close()
	if create {
		if err := top.Mkdir(driveFolder, 0o770); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	return top.OpenRoot(driveFolder)
}

// place writes a new file whole before it gets its name.
func place(r *os.Root, name string, b []byte) error {
	tmp := name + "." + newID()[:8] + ".new"
	f, err := r.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o660)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err == nil {
		// Windows refuses while someone is reading the file this replaces.
		for range 30 {
			if err = r.Rename(tmp, name); err == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	if err != nil {
		r.Remove(tmp)
	}
	return err
}

func readAll(r *os.Root, name string) ([]byte, error) {
	f, err := r.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readFrom(f)
}

func readFrom(f *os.File) ([]byte, error) {
	b, err := io.ReadAll(io.NewSectionReader(f, 0, maxBody+(1<<20)+1))
	if len(b) > maxBody+(1<<20) {
		return nil, errors.New("too large")
	}
	return b, err
}

type envelope struct {
	Run  string
	HTTP []byte
}

type answer struct {
	Stale bool
	HTTP  []byte
}

// shareDrive answers the requests that colleagues leave on the drive.
func shareDrive(st *Store, kit http.Handler, folder string) (stop func(), err error) {
	root, err := openDrive(folder, true)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() {
		working := map[string]context.CancelFunc{}
		for {
			s, want := st.get(), map[string]bool{}
			add := func(id string, serve func(context.Context)) {
				want[id] = true
				if working[id] == nil {
					c, end := context.WithCancel(ctx)
					working[id] = end
					wg.Go(func() { serve(c) })
				}
			}
			for _, v := range s.Invites {
				if time.Now().Before(v.Expires) {
					add("join "+v.ID, func(c context.Context) { answerJoin(c, st, root, v) })
				}
			}
			for _, x := range s.Computers {
				if x.Drive == nil {
					continue
				}
				if _, ok := s.computer(func(c Computer) bool { return c.ID == x.ID }); ok {
					add(x.ID, func(c context.Context) { answerComputer(c, st, kit, root, x) })
				}
			}
			for id, end := range working {
				if !want[id] {
					end()
					delete(working, id)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(300 * time.Millisecond):
			}
		}
	})
	return func() { cancel(); wg.Wait(); root.Close() }, nil
}

// answerJoin makes the folder for an invited computer and waits for it.
func answerJoin(ctx context.Context, st *Store, root *os.Root, v Invite) {
	keys, err := newPair(v.Secret, "join/"+v.ID)
	if err != nil {
		return
	}
	dir, err := ownFolder(root, v.ID)
	if err != nil {
		log.Printf("drive: %v", err)
		return
	}
	defer dir.Close()
	watch(ctx, dir, keys, func(r *http.Request) *http.Response {
		return record(door(st, http.NotFoundHandler(), func() (Computer, bool) { return Computer{}, false }, ""), r)
	})
}

func answerComputer(ctx context.Context, st *Store, kit http.Handler, root *os.Root, x Computer) {
	keys, err := sharedPair(st.get().Me.Drive, x.Drive, x.ID)
	if err != nil {
		return
	}
	dir, err := ownFolder(root, x.ID)
	if err != nil {
		log.Printf("drive: %v", err)
		return
	}
	defer dir.Close()
	h := door(st, kit, func() (Computer, bool) {
		return st.get().computer(func(c Computer) bool { return c.ID == x.ID })
	}, "")
	watch(ctx, dir, keys, func(r *http.Request) *http.Response { return record(h, r) })
}

func ownFolder(root *os.Root, id string) (*os.Root, error) {
	if err := root.Mkdir(id, 0o770); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	dir, err := root.OpenRoot(id)
	if err != nil {
		return nil, err
	}
	// The bell must exist before anyone looks for it.
	if f, err := dir.OpenFile("bell", os.O_CREATE|os.O_RDWR, 0o660); err != nil {
		dir.Close()
		return nil, err
	} else {
		f.Close()
	}
	return dir, nil
}

// watch answers each request once. A request made for an earlier run of the app
// is never carried out, so an old file cannot be used again.
func watch(ctx context.Context, dir *os.Root, keys pair, do func(*http.Request) *http.Response) {
	run := newID()
	if err := place(dir, "hello", seal(keys.answer, "hello", []byte(run))); err != nil {
		log.Printf("drive: %v", err)
		return
	}
	bell, err := dir.Open("bell")
	if err != nil {
		log.Printf("drive: %v", err)
		return
	}
	defer bell.Close()
	var wg sync.WaitGroup
	defer wg.Wait()
	seen, tries := map[string]bool{}, map[string]int{}
	busy := time.Now()
	slots := make(chan struct{}, 8)
	for {
		b := make([]byte, bellSize*32)
		n, _ := bell.ReadAt(b, 0)
		for i := 0; i+32 <= n; i += 32 {
			id := string(b[i : i+32])
			if seen[id] || !isID(id) {
				continue
			}
			busy = time.Now()
			raw, err := readAll(dir, id+".ask")
			if err != nil {
				if tries[id]++; tries[id] > 50 {
					seen[id] = true
				}
				continue
			}
			seen[id] = true
			dir.Remove(id + ".ask")
			plain, err := unseal(keys.ask, id, raw)
			var e envelope
			if err != nil || json.Unmarshal(plain, &e) != nil {
				continue
			}
			slots <- struct{}{}
			wg.Go(func() {
				defer func() { <-slots }()
				a := answer{Stale: e.Run != run}
				if !a.Stale {
					r, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(e.HTTP)))
					if err != nil {
						return
					}
					a.HTTP, _ = httputil.DumpResponse(do(r), true)
				}
				plain, _ := json.Marshal(a)
				// The colleague's app made this file and is holding it open.
				f, err := dir.OpenFile(id+".answer", os.O_WRONLY, 0)
				if err != nil {
					return
				}
				f.Write(seal(keys.answer, id, plain))
				f.Close()
			})
		}
		wait := drivePoll
		if time.Since(busy) > time.Minute {
			wait = 500 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

type recorder struct {
	code   int
	header http.Header
	body   bytes.Buffer
}

func (r *recorder) Header() http.Header { return r.header }
func (r *recorder) WriteHeader(c int) {
	if r.code == 0 && c >= 200 {
		r.code = c
	}
}
func (r *recorder) Write(b []byte) (int, error) { r.WriteHeader(200); return r.body.Write(b) }

func record(h http.Handler, r *http.Request) *http.Response {
	w := &recorder{header: http.Header{}}
	h.ServeHTTP(w, r)
	w.WriteHeader(200)
	w.header.Del("Content-Length")
	return &http.Response{StatusCode: w.code, ProtoMajor: 1, ProtoMinor: 1, Header: w.header, Body: io.NopCloser(&w.body), ContentLength: int64(w.body.Len()), Request: r}
}

// driveRoute sends requests through a colleague's own folder on the drive.
type driveRoute struct {
	mu   sync.Mutex
	dir  *os.Root
	keys pair
	run  string
	ids  []string
}

func newDriveRoute(folder, id string, keys pair) (*driveRoute, error) {
	root, err := openDrive(folder, false)
	if err != nil {
		return nil, fmt.Errorf("there is no “%s” folder in %s", driveFolder, folder)
	}
	defer root.Close()
	dir, err := root.OpenRoot(id)
	if err != nil {
		return nil, errors.New("the lead's Team Link has not made a folder for this computer yet")
	}
	return &driveRoute{dir: dir, keys: keys}, nil
}

// hello finds out which run of the lead's app is answering. Just after joining,
// the lead's app is still changing keys, and Windows may show the old file for
// about ten seconds.
func (d *driveRoute) hello() error {
	var b []byte
	for end := time.Now().Add(12 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		var err error
		if b, err = readAll(d.dir, "hello"); err == nil {
			if b, err = unseal(d.keys.answer, "hello", b); err == nil {
				break
			}
		}
		if time.Now().After(end) {
			return errNoAnswer
		}
	}
	d.mu.Lock()
	d.run = string(b)
	d.mu.Unlock()
	return nil
}

func (d *driveRoute) ring(id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ids = append(d.ids, id); len(d.ids) > bellSize {
		d.ids = d.ids[1:]
	}
	f, err := d.dir.OpenFile("bell", os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteAt([]byte(strings.Join(d.ids, "")), 0)
	return errors.Join(err, f.Close())
}

func (d *driveRoute) RoundTrip(r *http.Request) (*http.Response, error) {
	raw, err := httputil.DumpRequestOut(r, true)
	if err != nil {
		return nil, err
	}
	if len(raw) > maxBody {
		return nil, errors.New("that file is too large for Team Link")
	}
	for range 3 {
		d.mu.Lock()
		run := d.run
		d.mu.Unlock()
		if run == "" {
			if err := d.hello(); err != nil {
				return nil, err
			}
			continue
		}
		a, err := d.once(r.Context(), envelope{Run: run, HTTP: raw})
		if err != nil {
			return nil, err
		}
		if !a.Stale {
			return http.ReadResponse(bufio.NewReader(bytes.NewReader(a.HTTP)), r)
		}
		// The lead's app has started again since. It did nothing with this, so ask again.
		d.mu.Lock()
		d.run = ""
		d.mu.Unlock()
	}
	return nil, errNoAnswer
}

func (d *driveRoute) once(ctx context.Context, e envelope) (answer, error) {
	var a answer
	id := newID()
	f, err := d.dir.OpenFile(id+".answer", os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o660)
	if err != nil {
		return a, err
	}
	defer func() { f.Close(); d.dir.Remove(id + ".answer"); d.dir.Remove(id + ".ask") }()
	plain, _ := json.Marshal(e)
	if err := place(d.dir, id+".ask", seal(d.keys.ask, id, plain)); err != nil {
		return a, err
	}
	if err := d.ring(id); err != nil {
		return a, err
	}
	end := time.Now().Add(driveWait)
	for time.Now().Before(end) {
		if b, err := readFrom(f); err == nil && len(b) > 0 {
			// Half a file does not open, so this waits for the whole answer.
			if plain, err := unseal(d.keys.answer, id, b); err == nil {
				return a, json.Unmarshal(plain, &a)
			}
		}
		select {
		case <-ctx.Done():
			return a, ctx.Err()
		case <-time.After(drivePoll / 2):
		}
	}
	return a, errNoAnswer
}
