package acceptance

import (
	"os"
	"strings"
	"testing"
)

// AT-37: a panel can ask questions and hold sign-ups for a person to decide.
// The kit turns nobody down by itself.
func TestPanelScreening(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	study := b.readyStudy("Kit study")
	panel := b.post("/panels", "name", "Volunteers").ok().path
	b.post(panel, "name", "Volunteers", "privacy", "Kept for a year", "open", "on").ok()
	b.post(panel+"/questions", "label", "Do you book kit?", "kind", "single", "options", "Yes, often\nNever", "accept", "Yes, often", "required", "on").ok().has("Do you book kit?")
	join := b.get(panel).find(`(http://[^<]+/join/[^<]+)<`)
	v := s.browser()
	q := v.get(join).ok().has("Do you book kit?").find(`name="(q\d+)"`)
	sign := func(name, answer string) page {
		return v.post(join, "name", name, "email", strings.ToLower(name)+"@example.org", q, answer, "agree", "on")
	}
	sign("Nora", "").wants(422)
	// Someone who matches joins at once. Someone who does not waits, and is told the same.
	yes, no := sign("Mia", "Yes, often").ok().body, sign("Noel", "Never").ok().body
	if yes != no {
		t.Error("the page tells people whether their answers matched")
	}
	b.get(panel).ok().has("Noel", "Never", "Does not qualify", "1 member")
	b.post(study+"/panel", "panel", "1").ok().has("Mia", "1 person added").lacks(">Noel</a>")

	// With approval on, everyone waits.
	b.post(panel, "name", "Volunteers", "privacy", "Kept for a year", "open", "on", "approve", "on").ok()
	sign("Olga", "Yes, often").ok()
	b.get("/").ok().has("2 people waiting to join")
	b.post(panel+"/decide", "do", "approve").wants(422)
	b.post(panel+"/decide", "do", "approve", "who", "P-0003").ok().has("2 members")
	b.post(panel+"/decide", "do", "decline", "who", "P-0002").ok().has("Declined")
	b.get("/").ok().lacks("waiting to join")
	b.post(study+"/panel", "panel", "1").ok().has("Olga", "1 person added").lacks(">Noel</a>")
	// Signing up again does not undo a decision.
	sign("Noel", "Yes, often").ok()
	b.get(panel).ok().has("2 members", "Never")
	b.get("/participants/2/export").ok().has("Volunteers", "declined", "Never")

	// Nothing else holds someone who was declined, so they come up for deletion.
	b.get("/retention").ok().lacks("Noel")
	b.post("/policy/controls", "declined_days", "0").ok()
	sign("Pat", "Never").ok()
	b.post(panel+"/decide", "do", "decline", "who", "P-0004").ok()
	b.get("/retention").ok().has("Pat").lacks("Mia", "Olga")
	// Approving them after all puts the usual date back.
	b.post(panel+"/decide", "do", "approve", "who", "P-0004").ok()
	b.get("/retention").ok().lacks("Pat")

	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	s.login("rae@example.org").post(panel+"/decide", "do", "approve", "who", "P-0002").wants(403)

	b.translate(panel+"/languages/cy", "")
	v.get(join+"?lang=cy").ok().has(`<html lang="cy"`, "[cy] Do you book kit?", `value="Never"`)
}

// AT-38: one message can go to a whole panel, a copy for each person, and
// nothing goes until someone has read it.
func TestPanelMessages(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	panel := b.post("/panels", "name", "Volunteers").ok().path
	for i, n := range []string{"Ann", "Bob", "Cat"} {
		b.participant("name", n, "email", strings.ToLower(n)+"@example.org")
		b.post(panel+"/members", "participant", "P-000"+string(rune('1'+i))).ok()
	}
	b.post("/participants/3/status", "status", "do_not_contact").ok()
	b.post(panel+"/messages", "to", "member", "subject", "News", "body", "See {{session}}").wants(422).has("{{session}}")
	b.post(panel+"/messages", "to", "member", "subject", "News from {{panel}}", "body", "Dear {{name}}, hello.").ok().has("2 messages", "1 person left out", "P-0001", "P-0002").lacks("P-0003")
	b.get(panel+"/messages/1").ok().has("News from Volunteers", "Dear Ann, hello.", "ann@example.org").lacks("bob@example.org")
	b.post(panel+"/messages/1", "do", "send").wants(422) // no mail server here
	b.post(panel+"/messages/1", "do", "sent_by_hand").ok()
	b.post(panel+"/messages/1", "do", "sent_by_hand").wants(422)
	// A decision to stop contact applies to drafts already written.
	b.post("/participants/2/status", "status", "paused").ok()
	b.get(panel + "/messages/2").wants(422)
	b.get("/participants/1/export").ok().has("News from {{panel}}")
	b.post("/participants/1/erase", "confirm", "P-0001").ok()
	b.get(panel + "/messages").ok().lacks("P-0001")

	// Leaving the panel takes the messages with it, so none are missing from an export.
	b.post(panel+"/members", "participant", "P-0002", "remove", "1").ok()
	b.get(panel + "/messages").ok().lacks("P-0002")

	// Someone declined can be told, once.
	b.participant("name", "Dee", "email", "dee@example.org")
	b.post(panel+"/members", "participant", "P-0004").ok()
	b.post(panel+"/decide", "do", "decline", "who", "P-0004").ok()
	b.post(panel+"/messages", "to", "declined", "subject", "Your sign-up", "body", "Sorry {{name}}").ok().has("P-0004")
	b.post(panel+"/messages", "to", "declined", "subject", "Your sign-up", "body", "Sorry {{name}}").wants(422)

	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	s.login("rae@example.org").get(panel + "/messages").wants(403)
}

// AT-39: an organisation can add its own fields. Their values are treated like
// names: encrypted, exported, erased, and never given to an assistant.
func TestOwnFields(t *testing.T) {
	s := start(t)
	b := s.admin("permissive")
	b.post("/fields", "label", "Best time of day", "choices", "Morning\nEvening").ok().has("Best time of day")
	b.post("/fields", "label", "best time of day").wants(422)
	b.post("/fields", "label", "Email").wants(422)
	b.post("/fields", "label", "Service number").ok()
	form := b.get("/participants/new").ok().has("Best time of day", "Service number")
	when, number := form.find(`name="(f\d+)"`), "f2"
	b.post("/participants", "name", "Ann", when, "Midnight").wants(422)
	b.participant("name", "Ann", "role", "Rider", "ai_ok", "yes", when, "Evening", number, "ZX81-QQ")
	b.participant("name", "Bob", when, "Morning")
	b.get("/participants/1").ok().has("Best time of day", "Evening", "ZX81-QQ")
	b.get("/participants?q=zx81").ok().has("Ann").lacks("Bob")
	b.get("/participants/export.csv").ok().has("Best time of day", "ZX81-QQ")
	b.get("/participants/1/export").ok().has("ZX81-QQ")

	for _, f := range []string{"participants.db", "participants.db-wal"} {
		raw, _ := os.ReadFile(s.dir + "/" + f)
		if strings.Contains(string(raw), "ZX81-QQ") {
			t.Errorf("%s holds a value in the clear", f)
		}
	}
	b.post("/policy/controls", "ai_read_contact", "on", "ai_read_notes", "on").ok()
	if out := s.assistant(b.token()).must("list_participants", map[string]any{}); !strings.Contains(out, "Rider") || strings.Contains(out, "ZX81-QQ") {
		t.Errorf("assistant saw: %s", out)
	}

	b.post("/fields/2", "confirm", "Service number").ok()
	b.get("/participants/1").ok().has("Evening").lacks("ZX81-QQ")
	b.get("/participants/1/export").ok().lacks("ZX81-QQ")
	b.post("/participants/1/erase", "confirm", "P-0001").ok()
	b.get("/participants/1").ok().lacks("Evening")

	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	s.login("rae@example.org").get("/fields").wants(403)
}
