package acceptance

import (
	"strings"
	"testing"
	"time"
)

func today(days int) string { return time.Now().UTC().AddDate(0, 0, days).Format("2006-01-02") }

// AT-23: a file kept elsewhere is tracked until someone says it is gone, and
// withdrawal or erasure makes it due at once.
func TestFilesAreTrackedUntilDeleted(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	study := b.readyStudy("Recorded")
	for _, n := range []string{"Wilma Withdraws", "Erin Erased"} {
		b.participant("name", n)
	}
	b.post(study+"/people", "participant", "P-0001").ok()
	b.post(study+"/people", "participant", "P-0002").ok()
	b.post(study+"/people/1/consent", "version", "1", "method", "in person", "s1", "yes", "s2", "no", "signature", "Wilma").ok()
	b.post(study+"/files", "participant", "P-0001", "kind", "recording", "location", "", "delete_by", today(90)).wants(422)
	b.post(study+"/files", "participant", "P-0001", "kind", "recording", "location", "https://files.example.org/one", "delete_by", today(90)).ok().has("https://files.example.org/one")
	b.post(study+"/files", "participant", "P-0002", "kind", "transcript", "location", "Locked cabinet 4", "delete_by", today(90)).ok()
	b.get("/retention").ok().lacks("files.example.org", "cabinet 4")

	b.post(study + "/people/1/withdraw").ok()
	b.get("/retention").ok().has("https://files.example.org/one").lacks("cabinet 4")
	b.get("/participants/2/export").ok().has("Locked cabinet 4")

	// A researcher sees due files in their own studies and nothing else on that page.
	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	rae := s.login("rae@example.org")
	rae.get("/retention").ok().lacks("files.example.org", "Closed studies")
	rae.post(study+"/files/1", "do", "deleted").wants(404)
	b.post(study+"/team", "user", "2").ok()
	rae.get("/retention").ok().has("https://files.example.org/one").lacks("Closed studies")

	b.post("/participants/2/erase", "confirm", "P-0002").ok()
	b.get("/retention").ok().has("Locked cabinet 4")

	b.post(study+"/files/2", "do", "deleted").ok()
	b.get("/retention").ok().lacks("cabinet 4")
	b.get(study + "/files").ok().lacks("cabinet 4")
	b.post(study+"/files/1", "do", "keep", "delete_by", today(30)).ok()
	b.get("/retention").ok().lacks("files.example.org")
}

// AT-24: contact made outside the kit is on the person's page and in their
// export, hidden from assistants, and gone after an erasure.
func TestContactLog(t *testing.T) {
	s := start(t)
	b := s.admin("permissive")
	p := b.participant("name", "Cal Caller")
	b.post(p+"/contacts", "how", "phone", "on", today(1), "note", "From the future").wants(422)
	b.post(p+"/contacts", "how", "phone", "on", today(0), "note", "Asked for a morning slot").ok().has("Asked for a morning slot", "Ada Admin")
	b.get(p + "/export").ok().has("Asked for a morning slot")
	if out := s.assistant(b.token()).must("get_participant", map[string]any{"participant": "P-0001"}); strings.Contains(out, "morning") {
		t.Errorf("an assistant can read the contact log: %s", out)
	}
	b.post(p+"/erase", "confirm", "P-0001").ok()
	b.get(p).ok().lacks("Asked for a morning slot")
}

// AT-25: someone who has just taken part is not added to another study unless
// an administrator says so, and never by an assistant.
func TestRestBetweenStudies(t *testing.T) {
	s := start(t)
	b := s.admin("permissive")
	first, second := b.readyStudy("First"), b.readyStudy("Second")
	b.rules(first, "rest_days", "60").ok() // the strict study's rule holds in the other
	b.participant("name", "Bea Busy", "ai_ok", "yes")
	b.post(first+"/people", "participant", "P-0001").ok()
	b.post(first+"/sessions", "starts", today(-3)+"T10:00", "minutes", "30").ok()
	b.post(first+"/sessions/1", "participant", "P-0001").ok()
	b.post(first+"/sessions/1", "status", "done").ok()

	b.post(second+"/people", "participant", "P-0001").wants(422).has("resting")
	if out, failed := s.assistant(b.token()).call("add_person", map[string]any{"study": "S-002", "participant": "P-0001"}); !failed {
		t.Errorf("an assistant added someone who is resting: %s", out)
	}
	b.post(second+"/people", "participant", "P-0001", "anyway", "on").ok().has("Bea Busy")

	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	rae := s.login("rae@example.org")
	third := rae.readyStudy("Third")
	rae.post(third+"/people", "participant", "P-0001", "anyway", "on").wants(422).has("resting")
}

// AT-26: anyone on the team can record a data request; only administrators see
// the register; the date to answer by is never more than a calendar month away.
func TestDataRequests(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	study := b.readyStudy("Mine")
	b.participant("name", "Ravi Request")
	b.post(study+"/people", "participant", "P-0001").ok()
	b.post(study+"/team", "user", "2").ok()
	rae := s.login("rae@example.org")
	rae.post("/participants/1/requests", "kind", "access", "received", "2026-01-31").ok()
	rae.get("/requests").wants(403)
	rae.post("/requests/1", "outcome", "done").wants(403)
	b.get("/").ok().has("data request")
	b.get("/requests").ok().has("P-0001", "28 February 2026", "Overdue")
	b.post("/requests/1", "outcome", "done", "note", "Sent by hand").ok().has("Sent by hand")
	b.get("/").ok().lacks("data request")
}

// AT-27: approved wording and past studies can be reused; people and approvals do not carry over.
func TestReuse(t *testing.T) {
	s := start(t)
	b := s.admin("government")
	b.post("/templates", "name", "Bad", "subject", "Hi", "body", "Dear {{rank}}").wants(422)
	at := b.post("/templates", "name", "Kit study invitation", "subject", "Join {{study}}", "body", "Dear {{name}}, would you help?").ok().has("Kit study invitation").find(`href="/templates/(\d+)">Kit study`)
	study := b.readyStudy("Original")
	b.participant("name", "Not Copied")
	b.post(study+"/people", "participant", "P-0001").ok()
	b.get(study + "/messages?template=" + at).ok().has("would you help?")

	copied := b.post(study + "/copy").ok()
	copied.has("Copy of Original", "Record the ethics decision", "gatekeeper approval")
	b.get(copied.path + "/people").ok().lacks("P-0001</span>")
	b.get(copied.path + "/screener").ok().has("How often do you book kit?")
	b.get(copied.path + "/consent").ok().has("I agree to take part")
	b.post(copied.path+"/status", "status", "recruiting").wants(422)

	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	rae := s.login("rae@example.org")
	rae.post("/templates", "name", "Mine", "subject", "Hi", "body", "Hello").wants(403)
	rae.post(study + "/copy").wants(404)
}

// AT-28: one list of incentives covers every study the reader may see, without names.
func TestIncentivesAcrossStudies(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	one, two := b.readyStudy("One"), b.readyStudy("Two")
	b.participant("name", "Paid Person")
	for _, st := range []string{one, two} {
		b.post(st+"/people", "participant", "P-0001").ok()
	}
	b.post(one+"/incentives", "participant", "P-0001", "amount", "40", "kind", "=Voucher").ok()
	b.post(two+"/incentives", "participant", "P-0001", "amount", "25.50", "kind", "Voucher").ok()
	b.get("/incentives").ok().has("£40.00", "£25.50", "£65.50").lacks("Paid Person")
	b.get("/incentives.csv").ok().has("S-001,P-0001,40.00,'=Voucher,due", "25.50").lacks("Paid Person")
	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	b.post(two+"/team", "user", "2").ok()
	rae := s.login("rae@example.org")
	rae.get("/incentives").ok().has("£25.50").lacks("£40.00")
	rae.get("/incentives.csv").ok().lacks("40.00")
}

// AT-29: a panel joins a study in one step, leaving out anyone who should not
// be asked, and several people can be moved together.
func TestBulkSteps(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	study := b.readyStudy("Busy")
	panel := b.post("/panels", "name", "Volunteers").ok().path
	for _, n := range []string{"Ann Active", "Dan Donot", "Moe Moved"} {
		b.participant("name", n)
	}
	for _, p := range []string{"P-0001", "P-0002", "P-0003"} {
		b.post(panel+"/members", "participant", p).ok()
	}
	b.post("/participants/2/status", "status", "do_not_contact").ok()
	b.post(study+"/people", "participant", "P-0003").ok()
	b.post(study+"/panel", "panel", "1").ok().has("Ann Active", "1 person added", "2 left out").lacks("Dan Donot")
	b.post(study+"/stage", "stage", "shortlisted").wants(422)
	b.post(study+"/stage", "stage", "shortlisted", "who", "P-0001", "who", "P-0002").wants(422)
	page := b.post(study+"/stage", "stage", "shortlisted", "who", "P-0001", "who", "P-0003").ok()
	if n := strings.Count(page.body, `good">Shortlisted`) + strings.Count(page.body, `tag">Shortlisted`); n != 2 {
		t.Errorf("%d people shown as shortlisted, want 2", n)
	}
}
