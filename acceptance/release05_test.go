package acceptance

import (
	"strings"
	"testing"
)

// AT-41: each study has its own rules, chosen when it starts. A researcher
// cannot choose looser ones than an administrator allows, or change them later.
func TestEachStudyHasItsOwnRules(t *testing.T) {
	s := start(t)
	b := s.browser()
	b.post("/setup", "name", "Ada Admin", "email", "ada@example.org", "password", password, "again", password).ok()
	b.get("/studies/new").ok().has("How strict should this study be?", "Government and MOD", "Standard", "Permissive")
	b.post("/studies", "title", "Bad", "level", "anything").wants(422)

	s.level = "standard"
	open := b.readyStudy("Shop visits")
	screen := b.get(open + "/screener").ok().find(`(http://[^"<\s]+/screen/[A-Za-z0-9_-]+)`)
	s.browser().get(screen).ok()
	strict := b.post("/studies", "title", "Unit visits", "purpose", "Why", "lawful_basis", "consent", "level", "government").ok().has("Government and MOD").path
	b.get(strict + "/screener").ok().lacks("Share the screener")
	b.post(strict+"/status", "status", "recruiting").wants(422).has("ethics")
	// With nothing chosen, a study is strict.
	b.post("/studies", "title", "Not said").ok().has("Government and MOD")

	// Changing one study leaves the others alone.
	b.rules(strict, "public_forms", "on").ok().has("Your own mix")
	b.rules(open, "public_forms", "off").ok()
	s.browser().get(screen).wants(404)
	b.get(strict + "/screener").ok().has("Share the screener")
	b.rules(open, "public_forms", "perhaps").wants(422)
	b.rules(open, "mfa", "never").wants(422)                       // belongs to the whole kit
	b.post("/policy/controls", "require_ethics", "off").wants(422) // belongs to a study
	b.get("/audit").ok().has("study.rule", "public_forms: off to on")

	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	rae := s.login("rae@example.org")
	rae.get("/studies/new").ok().has("Government and MOD").lacks(`value="permissive"`, `value="standard"`)
	rae.post("/studies", "title", "Loose", "level", "standard").wants(403)
	mine := rae.post("/studies", "title", "Raes study").ok().path
	rae.get(mine + "/rules").ok().has("Government and MOD").lacks("Save the rules")
	rae.post(mine+"/rules", "level", "permissive").wants(403)
	rae.rules(mine, "public_forms", "on").wants(403)
	b.post("/policy/controls", "researcher_study_rules", "standard").ok()
	loose := rae.post("/studies", "title", "Wider", "level", "standard").ok().path
	rae.post("/studies", "title", "Too wide", "level", "permissive").wants(403)

	// A copy keeps the rules, but is no way round the limit.
	b.post(loose+"/rules", "level", "permissive").ok()
	rae.post(loose + "/copy").ok().has("Standard").lacks("Permissive")
	b.post(loose + "/copy").ok().has("Permissive")
}

// AT-42: an assistant follows each study's rules. A relaxed study cannot open
// up what the rules for people outside studies keep closed, and a "no" to AI
// given in one study holds in all of them.
func TestAssistantFollowsEachStudy(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	b.post("/policy/controls", "ai_read_contact", "off").ok()
	s.level = "permissive"
	loose := b.readyStudy("Loose")
	s.level = "government"
	strict := b.readyStudy("Strict")
	b.participant("name", "Ann Open", "email", "ann@example.org", "role", "Pilot", "notes", "Bad knee")
	b.participant("name", "Bob Shut", "email", "bob@example.org", "role", "Medic")
	for _, p := range []string{"P-0001", "P-0002"} {
		b.post(loose+"/people", "participant", p).ok()
		b.post(strict+"/people", "participant", p).ok()
	}
	a := s.assistant(b.token())
	in := func(study string) map[string]any { return map[string]any{"study": study} }
	if out := a.must("list_studies", nil); !strings.Contains(out, "Loose") || strings.Contains(out, "Strict") {
		t.Errorf("wrong studies: %s", out)
	}
	if out, failed := a.call("list_study_people", in("S-002")); !failed {
		t.Errorf("read a strict study: %s", out)
	}
	// Nobody on the team can open it while its rules keep AI out.
	b.post(strict+"/ai", "allowed", "on").wants(422)
	if out := a.must("list_study_people", in("S-001")); !strings.Contains(out, "Pilot") || !strings.Contains(out, "Medic") {
		t.Errorf("the relaxed study is missing people: %s", out)
	}

	b.rules(loose, "ai_read_contact", "on", "ai_read_notes", "on").ok()
	if out := a.must("list_study_people", in("S-001")); strings.Contains(out, "Ann") || strings.Contains(out, "knee") {
		t.Errorf("a study opened up someone's own record: %s", out)
	}
	b.post("/policy/controls", "ai_read_contact", "on").ok()
	if out := a.must("list_study_people", in("S-001")); !strings.Contains(out, "Ann Open") || strings.Contains(out, "knee") {
		t.Errorf("want the name and not the notes: %s", out)
	}

	b.post(strict+"/people/2/consent", "version", "1", "method", "in person", "s1", "yes", "s2", "no", "signature", "Bob").ok()
	if out := a.must("list_study_people", in("S-001")); strings.Contains(out, "Medic") {
		t.Errorf("a refusal in one study did not hold in another: %s", out)
	}

	// Changes follow the study too.
	if out := a.must("add_screener_question", map[string]any{"study": "S-001", "question": "Why?", "kind": "text"}); !strings.Contains(out, "Done") {
		t.Errorf("the relaxed study held a change: %s", out)
	}
	b.rules(loose, "ai_write_studies", "off").ok()
	if out, failed := a.call("add_screener_question", map[string]any{"study": "S-001", "question": "Why not?", "kind": "text"}); !failed {
		t.Errorf("changed a study against its rules: %s", out)
	}
	if out := a.must("describe_policy", nil); !strings.Contains(out, "S-001") || strings.Contains(out, "S-002") {
		t.Errorf("wrong rules described: %s", out)
	}
}

// AT-43: a new kit says what to do first, and a new study says what is left to
// do and where to do it.
func TestGettingStarted(t *testing.T) {
	s := start(t)
	b := s.browser()
	b.post("/setup", "name", "Ada Admin", "email", "ada@example.org", "password", password, "again", password).ok().
		has("Get started", `href="/studies/new"`, `href="/participants/new"`, `href="/participants/import"`, "participants.key", s.dir)
	study := b.post("/studies", "title", "First one", "level", "standard").ok().
		has("What to do next", `/edit#purpose"`, `/edit#lawful_basis"`, `/consent"`, `/screener"`).
		lacks("Start recruiting</button>", `/edit#ethics_status"`, `/edit#gatekeeper"`).path
	b.post(study+"/rules", "level", "government").ok()
	b.get(study).ok().has(`/edit#ethics_status"`, `/edit#gatekeeper"`)
	b.post(study+"/rules", "level", "standard").ok()
	b.get("/").ok().has("Get started") // still nobody to ask
	b.participant("name", "Pat")
	b.get("/").ok().lacks("Get started")

	b.post(study+"/edit", "title", "First one", "purpose", "Why", "lawful_basis", "consent", "ethics_status", "not_assessed").ok()
	b.post(study+"/consent", "title", "Taking part", "info", "About it", "statement", "I agree", "kind", "required").ok()
	b.get(study).ok().has("Start recruiting</button>")
	b.post(study+"/status", "status", "recruiting").ok().lacks("What to do next")

	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	s.login("rae@example.org").get("/").ok().has("No studies yet").lacks("Get started", "participants.key")
}
