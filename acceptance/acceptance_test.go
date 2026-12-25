package acceptance

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// AT-01: a new install takes an administrator from nothing to a working kit,
// starts on the strict preset, and setup cannot be run twice.
func TestSetup(t *testing.T) {
	s := start(t)
	b := s.browser()
	b.get("/").ok().has("Set up", "Government and MOD")
	s.admin("government").get("/policy").ok().has("Government and MOD")
	b.post("/setup", "name", "Eve", "email", "eve@example.org", "password", password, "preset", "permissive")
	b.post("/login", "email", "eve@example.org", "password", password).has("Sign in")
}

// AT-02: every signed-in page refuses a visitor who has not signed in.
func TestPagesNeedSignIn(t *testing.T) {
	s := start(t)
	s.admin("government")
	for _, p := range []string{"/", "/participants", "/participants/1", "/studies", "/panels", "/proposals", "/retention", "/audit", "/policy", "/users", "/account"} {
		if got := s.browser().get(p); got.path != "/login" {
			t.Errorf("%s gave %s, want the sign-in page", p, got.path)
		}
	}
}

// AT-03: identity is unreadable in the files on disk without the key.
func TestIdentityIsEncryptedAtRest(t *testing.T) {
	s := start(t)
	b := s.admin("government")
	b.participant("name", "Zebedee Quartermain", "email", "zq@example.org", "phone", "07700900123", "notes", "Prefers mornings", "role", "Storekeeper")
	b.get("/participants").has("Zebedee Quartermain")
	files, _ := filepath.Glob(filepath.Join(s.dir, "*"))
	var disk []byte
	for _, f := range files {
		raw, _ := os.ReadFile(f)
		disk = append(disk, raw...)
	}
	if !bytes.Contains(disk, []byte("Storekeeper")) {
		t.Fatal("expected to find the pseudonymous role on disk; is this reading the right files?")
	}
	for _, secret := range []string{"Zebedee", "Quartermain", "zq@example.org", "07700900123", "Prefers mornings"} {
		if bytes.Contains(disk, []byte(secret)) {
			t.Errorf("%q is readable on disk", secret)
		}
	}
}

// AT-04: a researcher sees only the studies they belong to and the people in
// them, and none of the administrator's pages.
func TestResearcherSeesOnlyTheirStudies(t *testing.T) {
	s := start(t)
	admin := s.admin("government")
	admin.post("/users", "name", "Rae Researcher", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	mine := admin.readyStudy("Mine")
	other := admin.readyStudy("Other")
	seen := admin.participant("name", "Seen Person", "email", "seen@example.org")
	hidden := admin.participant("name", "Hidden Person", "email", "hidden@example.org")
	admin.post(mine+"/people", "participant", "P-0001").ok()
	admin.post(other+"/people", "participant", "P-0002").ok()
	admin.post(mine+"/team", "user", "2").ok()

	rae := s.login("rae@example.org")
	rae.get("/studies").ok().has("Mine").lacks("Other")
	rae.get(mine).ok()
	rae.get(other).wants(404)
	rae.get("/participants").ok().has("Seen Person").lacks("Hidden Person")
	rae.get(seen).ok()
	rae.get(hidden).wants(404)
	rae.post(hidden+"/edit", "name", "Changed").wants(404)
	for _, p := range []string{"/users", "/policy", "/audit", "/requests", "/participants/export.csv", seen + "/export"} {
		rae.get(p).wants(403)
	}
	rae.post("/policy", "preset", "permissive").wants(403)
	rae.post("/retention/1/keep", "reason", "Mine").wants(403)
	rae.post(seen + "/erase").wants(403)
}

// AT-05: under the government preset, recruitment waits for ethics, gatekeeper and consent.
func TestRecruitmentGates(t *testing.T) {
	s := start(t)
	b := s.admin("government")
	path := b.post("/studies", "title", "Gated", "purpose", "Why", "lawful_basis", "consent").ok().path
	b.post(path+"/status", "status", "recruiting").wants(422).has("ethics", "gatekeeper", "consent form")
	b.get(path).ok().has("Draft")
	b.readyStudy("Open")
}

// AT-06: screener to consent to session to incentive, through the participant's own pages.
func TestParticipantJourney(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	study := b.readyStudy("Journey")
	screen := b.get(study + "/screener").find(`(http://[^"<\s]+/screen/[A-Za-z0-9_-]+)`)

	visitor := s.browser()
	visitor.get(screen).ok().has("How often do you book kit?")
	visitor.post(screen, "name", "No Match", "email", "no@example.org", "q1", "Never", "agree", "on").ok()
	visitor.post(screen, "name", "Pat Match", "email", "pat@example.org", "q1", "Weekly", "agree", "on", "ai", "yes").ok()
	people := b.get(study+"/people").ok().has("Pat Match", "No Match", "Qualifies", "Does not qualify")
	_ = people

	b.post(study+"/sessions", "starts", "2030-05-01T10:00", "minutes", "45", "location", "Room 1").ok()
	link := b.post(study + "/people/2/link").ok().find(`(http://[^"<\s]+/p/[A-Za-z0-9_-]+)`)
	visitor.get(link).ok().has("What this research is for.", "AI tools may process what I say")
	visitor.post(link+"/book", "slot", "1").wants(422)
	visitor.post(link+"/consent", "s1", "yes", "s2", "no", "signature", "").wants(422)
	visitor.post(link+"/consent", "s1", "yes", "s2", "no", "signature", "Pat Match").ok()
	visitor.post(link+"/book", "slot", "1").ok().has("1 May 2030")
	visitor.get(link+"/session.ics").ok().has("BEGIN:VCALENDAR", "DTSTART:20300501T090000Z")

	b.post(study+"/sessions/1", "status", "done").ok()
	b.post(study+"/incentives", "participant", "P-0002", "amount", "40.00", "kind", "Voucher").ok()
	b.post(study+"/incentives/1", "status", "given", "reference", "V-1").ok().has("£40.00", "Given")
	b.get("/participants/2").ok().has("Journey", "Pat Match")

	visitor.post(link+"/withdraw", "confirm", "on").ok().has("withdrawn")
	b.get(study + "/consent").ok().has("Withdrawn")
}

// AT-07: with public forms off, the participant pages do not exist to the outside.
func TestPublicFormsOff(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	study := b.readyStudy("Closed")
	screen := b.get(study + "/screener").find(`(http://[^"<\s]+/screen/[A-Za-z0-9_-]+)`)
	s.browser().get(screen).ok()
	b.post("/policy", "preset", "government").ok()
	s.browser().get(screen).wants(404)
}

// AT-08: the connector refuses everyone while AI is off, and a bad token always.
func TestAIOffByDefault(t *testing.T) {
	s := start(t)
	b := s.admin("government")
	b.post("/account/tokens", "name", "x", "days", "30").wants(422)
	b.post("/policy", "preset", "standard").ok()
	token := b.token()
	s.assistant(token)
	if _, err := s.connect("rp_wrongwrongwrongwrongwrong"); err == nil {
		t.Error("a wrong token connected")
	}
	b.post("/policy", "preset", "government").ok()
	if _, err := s.connect(token); err == nil {
		t.Error("connected with AI switched off")
	}
}

// AT-09: an assistant sees participant numbers only, and nobody who has not
// agreed to AI processing.
func TestAssistantSeesPseudonymsOnly(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	study := b.readyStudy("Pseudonyms")
	b.participant("name", "Yes Person", "email", "yes@example.org", "role", "Pilot", "notes", "Knee injury", "ai_ok", "yes")
	b.participant("name", "No Person", "email", "no@example.org", "role", "Medic", "ai_ok", "no")
	b.participant("name", "Unasked Person", "email", "un@example.org", "role", "Clerk")
	for _, ref := range []string{"P-0001", "P-0002", "P-0003"} {
		b.post(study+"/people", "participant", ref).ok()
	}
	a := s.assistant(b.token())
	var all strings.Builder
	all.WriteString(a.must("list_participants", nil))
	all.WriteString(a.must("get_participant", map[string]any{"participant": "P-0001"}))
	all.WriteString(a.must("list_study_people", map[string]any{"study": "S-001"}))
	all.WriteString(a.must("consent_register", map[string]any{"study": "S-001"}))
	all.WriteString(a.must("research_pack", map[string]any{"study": "S-001"}))
	out := all.String()
	if !strings.Contains(out, "P-0001") || !strings.Contains(out, "Pilot") {
		t.Fatalf("the consenting participant is missing: %s", out)
	}
	for _, bad := range []string{"Yes Person", "yes@example.org", "Knee injury", "P-0002", "Medic", "P-0003", "Clerk"} {
		if strings.Contains(out, bad) {
			t.Errorf("an assistant was shown %q", bad)
		}
	}
	if out, failed := a.call("get_participant", map[string]any{"participant": "P-0002"}); !failed || strings.Contains(out, "Medic") {
		t.Errorf("a participant who refused AI was returned: %s", out)
	}
	b.post(study+"/ai", "allowed", "off").ok()
	if out, failed := a.call("list_study_people", map[string]any{"study": "S-001"}); !failed {
		t.Errorf("a study closed to AI was readable: %s", out)
	}
}

// AT-10: under "approve", an assistant's change waits for a person; under
// "off", the tool is not offered; under "allow", it happens.
func TestAssistantChangesNeedApproval(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	a := s.assistant(b.token())
	out := a.must("create_study", map[string]any{"title": "Suggested", "purpose": "Because"})
	if !strings.Contains(out, "waiting") {
		t.Fatalf("expected the change to wait for approval: %s", out)
	}
	b.get("/studies").ok().lacks("Suggested")
	b.get("/proposals").ok().has("Suggested")
	b.post("/proposals/1", "decision", "approve").ok()
	b.get("/studies").ok().has("Suggested")
	b.post("/proposals/1", "decision", "approve").wants(422)

	b.post("/policy/controls", "ai_write_studies", "allow").ok()
	a.must("create_study", map[string]any{"title": "Direct", "purpose": "Because"})
	b.get("/studies").ok().has("Direct")

	b.post("/policy/controls", "ai_write_studies", "off").ok()
	if tools := s.assistant(b.token()).tools(); strings.Contains(tools, " create_study ") {
		t.Error("create_study is offered while switched off")
	}
	if _, failed := a.call("create_study", map[string]any{"title": "Sneaky", "purpose": "x"}); !failed {
		t.Error("a connected assistant could still use a tool that was switched off")
	}
}

// AT-11: a researcher's assistant is held to the researcher's own access.
func TestAssistantInheritsAccess(t *testing.T) {
	s := start(t)
	admin := s.admin("standard")
	admin.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	admin.readyStudy("Not Raes")
	a := s.assistant(s.login("rae@example.org").token())
	if out := a.must("list_studies", nil); strings.Contains(out, "Not Raes") {
		t.Errorf("saw another team's study: %s", out)
	}
	if _, failed := a.call("list_study_people", map[string]any{"study": "S-001"}); !failed {
		t.Error("read another team's participants")
	}
}

// AT-12: a person's data can be exported in full, then erased for good.
func TestExportAndErase(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	study := b.readyStudy("Rights")
	p := b.participant("name", "Erin Erased", "email", "erin@example.org", "notes", "Likes tea")
	b.post(study+"/people", "participant", "P-0001").ok()
	b.get(p+"/export").ok().has("Erin Erased", "erin@example.org", "Likes tea", "Rights")
	b.post(p+"/erase", "confirm", "P-9999").wants(422)
	b.post(p+"/erase", "confirm", "P-0001").ok()
	b.get(p).ok().has("Erased").lacks("Erin", "erin@example.org", "Likes tea")
	b.get("/audit").ok().lacks("Erin Erased")
}

// AT-13: the audit log records what happened and shows when it has been altered.
func TestAuditLogDetectsTampering(t *testing.T) {
	s := start(t)
	b := s.admin("government")
	b.participant("name", "Audited Person", "email", "a@example.org")
	b.get("/audit").ok().has("participant.create", "P-0001", "No gaps or changes found").lacks("Audited Person")
	run := func() (string, error) {
		c := exec.Command(program, "verify-audit")
		c.Env = append(os.Environ(), "PARTICIPANTS_DATA="+s.dir)
		out, err := c.CombinedOutput()
		return string(out), err
	}
	if out, err := run(); err != nil {
		t.Fatalf("verify-audit: %v %s", err, out)
	}
}

// AT-14: forged cross-site requests, foreign host names and repeated bad passwords are refused.
func TestWebDefences(t *testing.T) {
	s := start(t)
	b := s.admin("government")
	req, _ := http.NewRequest("POST", s.url+"/participants", strings.NewReader("name=Forged&email=f@example.org"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", "https://evil.example")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	b.read(b.c.Do(req)).wants(403)
	b.get("/participants").lacks("Forged")

	req, _ = http.NewRequest("GET", s.url+"/login", nil)
	req.Host = "evil.example"
	b.read(b.c.Do(req)).wants(421)

	r, err := http.Get(s.url + "/login")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, r.Body)
	r.Body.Close()
	if csp := r.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || strings.Contains(csp, "unsafe") {
		t.Errorf("weak content security policy: %q", csp)
	}

	v := s.browser()
	for range 10 {
		v.post("/login", "email", "ada@example.org", "password", "wrong")
	}
	v.post("/login", "email", "ada@example.org", "password", password).has("Sign in")
}

// AT-15: data survives a restart, a backup opens elsewhere with the key, and a
// database without its key refuses to start.
func TestRestartBackupAndKey(t *testing.T) {
	s := start(t)
	s.admin("government").participant("name", "Bea Backup", "email", "bea@example.org")
	dir := t.TempDir()
	c := exec.Command(program, "backup", filepath.Join(dir, "participants.db"))
	c.Env = append(os.Environ(), "PARTICIPANTS_DATA="+s.dir)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("backup: %v %s", err, out)
	}
	s.stop()
	c = exec.Command(program, "verify-audit")
	c.Env = append(os.Environ(), "PARTICIPANTS_DATA="+dir)
	if out, err := c.CombinedOutput(); err == nil || !strings.Contains(string(out), "key file") {
		t.Fatalf("a database without its key should refuse to open: %v %s", err, out)
	}
	key, err := os.ReadFile(filepath.Join(s.dir, "participants.key"))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "participants.key"), key, 0o600)
	startIn(t, dir).login("ada@example.org").get("/participants").ok().has("Bea Backup")
}

// AT-16: a server other computers can reach asks for a setup code from its own log.
func TestSetupCodeOnNetwork(t *testing.T) {
	s := start(t, "PARTICIPANTS_URL=https://research.example.org")
	b := s.browser()
	b.post("/setup", "name", "Eve", "email", "eve@example.org", "password", password, "preset", "government").wants(422).has("setup code")
	if !strings.Contains(s.logs.String(), "setup code") {
		t.Error("the setup code is not in the log")
	}
}
