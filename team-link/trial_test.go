package main

import (
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestTrial is the two-computer trial. It runs once on each computer, with
// TRIAL set to lead or colleague. HANDOFF is a folder both can reach: it stands
// in for the chat and phone calls between two people, and carries nothing else.
// ROUTE is office or drive, and SHARE is the drive's folder as this computer sees it.
// OUTAGE=1 says that the drive will go away for a while, once asked.
// BLOCKED=1 says that a firewall should stop the colleague.
func TestTrial(t *testing.T) {
	who := os.Getenv("TRIAL")
	if who == "" {
		t.Skip("set TRIAL to run half of a two-computer trial")
	}
	h := handoff{t, os.Getenv("HANDOFF")}
	host, _ := os.Hostname()
	t.Logf("%s is on %s, addresses %v", who, host, addresses("-"))
	if who == "lead" {
		trialLead(t, h, os.Getenv("ROUTE"), os.Getenv("SHARE"))
	} else {
		trialColleague(t, h, os.Getenv("SHARE"))
	}
}

type handoff struct {
	t   *testing.T
	dir string
}

func (h handoff) say(name, text string) {
	h.t.Helper()
	f := filepath.Join(h.dir, name)
	if err := errors.Join(os.WriteFile(f+".part", []byte(text), 0o666), os.Rename(f+".part", f)); err != nil {
		h.t.Fatal(err)
	}
	h.t.Logf("%s  said %q", time.Now().Format("15:04:05"), name)
}

func (h handoff) hear(name string) string {
	h.t.Helper()
	for range 1200 {
		if b, err := os.ReadFile(filepath.Join(h.dir, name)); err == nil {
			return string(b)
		}
		time.Sleep(100 * time.Millisecond)
	}
	h.t.Fatalf("never heard %q", name)
	return ""
}

func trialLead(t *testing.T, h handoff, route, share string) {
	k := kit(t)
	always(k)
	lead := teamLink(t, k.port)
	lead.setOffice(os.Getenv("OFFICE_PORT"), t)
	if os.Getenv("ASK_IT") != "" {
		// The rule is exactly what the page tells the lead to send to IT.
		h.say("rule", html.UnescapeString(find(t, lead.get("/lead"), `mono">(New-NetFirewallRule.*?)</p>`)))
		h.hear("rule added")
	}
	lead.share(route, share)
	h.say("code", lead.code("Trial laptop"))
	if os.Getenv("BLOCKED") != "" {
		h.hear("blocked")
		return
	}
	number6 := h.hear("number")
	w := lead.must(lead.get("/lead"), 200, "Trial laptop")
	if got := find(t, w, number); got != number6 {
		t.Fatalf("numbers differ: %s here, %s there", got, number6)
	}
	id := find(t, w, `name="id" value="(\w+)"`)
	lead.must(lead.post("/lead/let", "id", id), 200, "Computers you have let in")
	h.say("let in", "")

	h.hear("added")
	if n := strings.Count(k.admin.get("/participants/export.csv").body, "@example.org"); n != 20 {
		t.Errorf("%d people reached the kit, want 20", n)
	}
	want := 21
	if os.Getenv("OUTAGE") != "" {
		want++
		h.say("cut the drive", "")
		h.hear("drive is back")
		h.hear("working again")
	}
	lead.kill()
	h.say("closed", "")
	h.hear("noticed")
	lead.open(t)
	lead.share(route, share)
	h.say("open again", "")
	h.hear("carried on")
	lead.must(lead.post("/lead/remove", "id", id), 200, "")
	h.say("removed", "")
	h.hear("shut out")
	if n := strings.Count(k.admin.get("/participants/export.csv").body, "@example.org"); n != want {
		t.Errorf("%d people in the kit at the end, want %d", n, want)
	}
}

// setOffice starts Team Link again on a known port, for a firewall rule to name.
func (l *link) setOffice(port string, t *testing.T) {
	if port != "" {
		l.kill()
		l.env = append(l.env, "TEAMLINK_OFFICE_PORT="+port)
		l.open(t)
	}
}

func trialColleague(t *testing.T, h handoff, share string) {
	code := h.hear("code")
	c := teamLink(t, "1")
	began := time.Now()
	p := c.post("/join", "code", code, "folder", share)
	if os.Getenv("BLOCKED") != "" {
		if p.status != 422 || !strings.Contains(p.body, "Could not reach") {
			t.Errorf("expected to be blocked, but got %d", p.status)
		}
		t.Logf("blocked, and told so after %v", time.Since(began).Round(time.Second))
		h.say("blocked", "")
		return
	}
	h.say("number", find(t, c.must(p, 200, "Read this number"), number))
	h.hear("let in")
	c.must(c.get("/join"), 200, "You are connected")
	b := c.kit()
	signIn(t, b, "c0@example.org")
	began = time.Now()
	add := func(i int) page {
		return b.post("/participants", "name", fmt.Sprintf("Zebedee %d", i), "email", fmt.Sprintf("z%d@example.org", i))
	}
	for i := range 20 {
		b.must(add(i), 200, "Zebedee")
	}
	t.Logf("20 people added, %v each (two pages)", (time.Since(began) / 20).Round(time.Millisecond))
	h.say("added", "")

	if os.Getenv("OUTAGE") != "" {
		h.hear("drive is back")
		began = time.Now()
		for b.get("/participants").status != 200 {
			if time.Since(began) > 90*time.Second {
				t.Fatal("did not recover after the drive came back")
			}
			time.Sleep(time.Second)
		}
		t.Logf("working %v after the drive came back", time.Since(began).Round(time.Second))
		b.must(add(50), 200, "Zebedee")
		h.say("working again", "")
	}

	h.hear("closed")
	began = time.Now()
	b.must(b.get("/participants"), 502, "not answering")
	t.Logf("told that the lead's computer is not answering after %v", time.Since(began).Round(time.Millisecond))
	h.say("noticed", "")
	h.hear("open again")
	b.must(add(20), 200, "Zebedee")
	h.say("carried on", "")
	h.hear("removed")
	began = time.Now()
	last := b.get("/participants")
	if last.status != 403 || strings.Contains(last.body, "Zebedee") {
		t.Errorf("after being removed: %d, want 403", last.status)
	}
	t.Logf("removed, and shown %q after %v", regexp.MustCompile(`<h1>(.*?)</h1>`).FindString(last.body), time.Since(began).Round(time.Millisecond))
	h.say("shut out", "")
}
