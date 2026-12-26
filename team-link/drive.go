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
//	beat            changed by the lead every two seconds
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
	driveWait   = 45 * time.Second // for an answer
	beatEvery   = 2 * time.Second
	beatWait    = 10 * time.Second // without a beat, before the lead's app is taken to be closed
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

// shareDrive answers the requests that colleagues leave on the drive. If the
// drive goes away, it carries on when the drive comes back.
func shareDrive(st *Store, kit http.Handler, folder string) (stop func(), err error) {
	root, err := openDrive(folder, true)
	if err != nil {
		return nil, err
	}
	root.Close()
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	wg.Go(func() {
		working := map[string]context.CancelFunc{}
		for {
			s, want := st.get(), map[string]bool{}
			add := func(name, id string, keys func() (pair, error), h http.Handler) {
				want[name] = true
				if working[name] != nil {
					return
				}
				c, end := context.WithCancel(ctx)
				working[name] = end
				wg.Go(func() {
					k, err := keys()
					for err == nil && c.Err() == nil {
						if e := serveFolder(c, folder, id, k, h); e != nil && c.Err() == nil {
							log.Printf("the shared drive: %v", e)
						}
						select {
						case <-c.Done():
						case <-time.After(time.Second):
						}
					}
				})
			}
			for _, v := range s.Invites {
				if time.Now().Before(v.Expires) {
					add("join "+v.ID, v.ID, func() (pair, error) { return newPair(v.Secret, "join/"+v.ID) },
						door(st, http.NotFoundHandler(), func() (Computer, bool) { return Computer{}, false }, ""))
				}
			}
			for _, x := range s.Computers {
				find := func() (Computer, bool) {
					return st.get().computer(func(c Computer) bool { return c.ID == x.ID })
				}
				if _, ok := find(); ok && x.Drive != nil {
					add(x.ID, x.ID, func() (pair, error) { return sharedPair(s.Me.Drive, x.Drive, x.ID) }, door(st, kit, find, ""))
				}
			}
			for name, end := range working {
				if !want[name] {
					end()
					delete(working, name)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(300 * time.Millisecond):
			}
		}
	})
	return func() { cancel(); wg.Wait() }, nil
}

func serveFolder(ctx context.Context, folder, id string, keys pair, h http.Handler) error {
	root, err := openDrive(folder, true)
	if err != nil {
		return err
	}
	defer root.Close()
	dir, err := ownFolder(root, id)
	if err != nil {
		return err
	}
	defer dir.Close()
	return watch(ctx, dir, keys, func(r *http.Request) *http.Response { return record(h, r) })
}

func ownFolder(root *os.Root, id string) (*os.Root, error) {
	if err := root.Mkdir(id, 0o770); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	dir, err := root.OpenRoot(id)
	if err != nil {
		return nil, err
	}
	// These must exist before anyone looks for them.
	for _, name := range []string{"bell", "beat"} {
		f, err := dir.OpenFile(name, os.O_CREATE|os.O_RDWR, 0o660)
		if err != nil {
			dir.Close()
			return nil, err
		}
		f.Close()
	}
	return dir, nil
}

// beat shows colleagues that the lead's app is still there.
func beat(ctx context.Context, dir *os.Root) error {
	for {
		f, err := dir.OpenFile("beat", os.O_WRONLY, 0)
		if err == nil {
			_, err = f.WriteAt([]byte(newID()), 0)
			err = errors.Join(err, f.Close())
		}
		if err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(beatEvery):
		}
	}
}

// watch answers each request once. A request made for an earlier run of the app
// is never carried out, so an old file cannot be used again.
func watch(ctx context.Context, dir *os.Root, keys pair, do func(*http.Request) *http.Response) error {
	run := newID()
	if err := place(dir, "hello", seal(keys.answer, "hello", []byte(run))); err != nil {
		return err
	}
	bell, err := dir.Open("bell")
	if err != nil {
		return err
	}
	defer bell.Close()
	ctx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	lost := make(chan error, 1)
	wg.Go(func() { lost <- beat(ctx, dir) })
	seen, tries := map[string]bool{}, map[string]int{}
	busy := time.Now()
	slots := make(chan struct{}, 8)
	for {
		b := make([]byte, bellSize*32)
		n, err := bell.ReadAt(b, 0)
		if err != nil && err != io.EOF {
			return err
		}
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
		case err := <-lost:
			return err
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
	folder, id string
	keys       pair

	mu  sync.Mutex
	dir *os.Root // nil until it is needed, and again after the drive goes away
	run string
	ids []string
}

func newDriveRoute(folder, id string, keys pair) (*driveRoute, error) {
	d := &driveRoute{folder: folder, id: id, keys: keys}
	root, err := openDrive(folder, false)
	if err != nil {
		return nil, fmt.Errorf("there is no “%s” folder in %s", driveFolder, folder)
	}
	root.Close()
	_, err = d.open()
	return d, err
}

// open finds this computer's folder. If the shared folder is there but this
// computer's own is not, the lead has removed it.
func (d *driveRoute) open() (*os.Root, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dir != nil {
		return d.dir, nil
	}
	root, err := openDrive(d.folder, false)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	dir, err := root.OpenRoot(d.id)
	if err != nil {
		return nil, errRefused
	}
	d.dir = dir
	return dir, nil
}

func (d *driveRoute) lost(dir *os.Root) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dir == dir {
		d.dir, d.run = nil, ""
		dir.Close()
	}
}

// hello finds out which run of the lead's app is answering. Just after joining,
// the lead's app is still changing keys, and Windows may show the old file for
// about ten seconds.
func (d *driveRoute) hello(dir *os.Root) (string, error) {
	d.mu.Lock()
	run := d.run
	d.mu.Unlock()
	if run != "" {
		return run, nil
	}
	for end := time.Now().Add(12 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		b, err := readAll(dir, "hello")
		if err == nil {
			if b, err = unseal(d.keys.answer, "hello", b); err == nil {
				d.mu.Lock()
				d.run = string(b)
				d.mu.Unlock()
				return string(b), nil
			}
		} else if !errors.Is(err, os.ErrNotExist) || time.Now().After(end) {
			return "", err
		}
		if time.Now().After(end) {
			return "", errNoAnswer
		}
	}
}

func (d *driveRoute) ring(dir *os.Root, id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ids = append(d.ids, id); len(d.ids) > bellSize {
		d.ids = d.ids[1:]
	}
	f, err := dir.OpenFile("bell", os.O_WRONLY, 0)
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
	last := errNoAnswer
	for range 3 {
		dir, err := d.open()
		if err != nil {
			return nil, err
		}
		run, err := d.hello(dir)
		var a answer
		sent := false
		if err == nil {
			a, sent, err = d.once(r.Context(), dir, envelope{Run: run, HTTP: raw})
		}
		if err == nil && !a.Stale {
			return http.ReadResponse(bufio.NewReader(bytes.NewReader(a.HTTP)), r)
		}
		if err == nil {
			// The lead's app has started again since. It did nothing with this, so ask again.
			d.mu.Lock()
			d.run = ""
			d.mu.Unlock()
			continue
		}
		if r.Context().Err() != nil {
			return nil, err // the person moved on, and nothing is wrong
		}
		// The drive may have come back, or this computer may have been removed: look again.
		d.lost(dir)
		if last = err; sent {
			if _, e := d.open(); errors.Is(e, errRefused) {
				return nil, e
			}
			return nil, err
		}
	}
	return nil, last
}

// once leaves one request and waits for its answer. sent says whether the
// lead's app may have seen it, so that nothing is ever done twice.
func (d *driveRoute) once(ctx context.Context, dir *os.Root, e envelope) (a answer, sent bool, err error) {
	id := newID()
	f, err := dir.OpenFile(id+".answer", os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o660)
	if err != nil {
		return a, false, err
	}
	defer func() { f.Close(); dir.Remove(id + ".answer"); dir.Remove(id + ".ask") }()
	pulse, err := dir.Open("beat")
	if err != nil {
		return a, false, err
	}
	defer pulse.Close()
	plain, _ := json.Marshal(e)
	if err := place(dir, id+".ask", seal(d.keys.ask, id, plain)); err != nil {
		return a, false, err
	}
	if err := d.ring(dir, id); err != nil {
		return a, true, err
	}
	end := time.Now().Add(driveWait)
	alive, was := time.Now(), ""
	for time.Now().Before(end) && time.Since(alive) < beatWait {
		if b, err := readFrom(f); err == nil && len(b) > 0 {
			// Half a file does not open, so this waits for the whole answer.
			if plain, err := unseal(d.keys.answer, id, b); err == nil {
				return a, true, json.Unmarshal(plain, &a)
			}
		}
		b := make([]byte, 32)
		if n, _ := pulse.ReadAt(b, 0); n > 0 && string(b[:n]) != was {
			alive, was = time.Now(), string(b[:n])
		}
		select {
		case <-ctx.Done():
			return a, true, ctx.Err()
		case <-time.After(drivePoll / 2):
		}
	}
	return a, true, errNoAnswer
}
