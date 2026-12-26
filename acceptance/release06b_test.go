package acceptance

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

const newPassword = "a different long password"

// newLink runs the command that someone at the computer that holds the data can run.
func (s *server) newLink() string {
	s.t.Helper()
	cmd := exec.Command(program, "new-password")
	cmd.Env = append(os.Environ(), "PARTICIPANTS_DATA="+s.dir, "PARTICIPANTS_ADDR="+strings.TrimPrefix(s.url, "http://"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		s.t.Fatalf("new-password: %v\n%s", err, out)
	}
	link := regexp.MustCompile(regexp.QuoteMeta(s.url) + `/login/new/[\w-]+`).FindString(string(out))
	if link == "" {
		s.t.Fatalf("no link in: %s", out)
	}
	return link
}

// AT-47: an administrator with no colleague to ask can set a new password from
// the computer that holds the data, even while their account is locked.
func TestOnlyAdministratorGetsBackIn(t *testing.T) {
	s := start(t)
	b := s.admin("government")
	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	v := s.browser()
	for range 11 {
		v.post("/login", "email", "ada@example.org", "password", "wrong")
	}
	v.post("/login", "email", "ada@example.org", "password", password).has("Sign in to")
	v.get("/login").ok().has("/login/forgotten")
	v.get("/login/forgotten").ok().has("participants new-password").lacks("ada@example.org").lacks("research-participants:")

	first, link := s.newLink(), s.newLink()
	v.get(first).wants(404)
	v.get(link).ok().has("ada@example.org").lacks("rae@example.org")
	v.post(link, "user", "1", "password", newPassword, "again", "something else entirely").wants(422).has("not the same")
	v.post(link, "user", "1", "password", "short", "again", "short").wants(422).has("12 characters")
	v.post(link, "user", "2", "password", newPassword, "again", newPassword).wants(422)
	v.post(link, "user", "1", "password", newPassword, "again", newPassword).ok().lacks("Sign in to")
	v.get("/audit").ok().has("user.recover").has("Command line")
	// The link works once, and what was open before is closed.
	s.browser().get(link).wants(404)
	b.get("/settings").has("Sign in to")
	n := s.browser()
	n.post("/login", "email", "ada@example.org", "password", password).wants(422)
	n.post("/login", "email", "ada@example.org", "password", newPassword).ok().lacks("Sign in to")
}

// AT-48: a new password does not get round the second step, unless the person says
// they have lost that too, which only the same link allows.
func TestNewPasswordKeepsTheSecondStep(t *testing.T) {
	s := start(t)
	b := s.admin("government")
	secret := b.get("/login/code").ok().find(`class="mono">([A-Z2-7]{32})<`)
	b.post("/login/code", "code", authenticator(secret)).ok()

	v := s.browser()
	if p := v.post(s.newLink(), "user", "1", "password", newPassword, "again", newPassword); p.path != "/login/code" || strings.Contains(p.body, "otpauth") {
		t.Fatalf("got %s", p.path)
	}
	v = s.browser()
	v.post(s.newLink(), "user", "1", "password", newPassword, "again", newPassword, "second", "lost").ok()
	v.get("/login/code").ok().has("Set up your second sign-in step").lacks(secret)
}

// AT-49: the Mac app offers the same thing with a button, and set-up asks for the
// password twice, because a slip there would lock the only account.
func TestForgottenPasswordInTheMacApp(t *testing.T) {
	s := start(t, "PARTICIPANTS_APP_PATH="+t.TempDir(), "PARTICIPANTS_UPDATE_DIR="+t.TempDir()+"/new")
	b := s.browser()
	b.post("/setup", "name", "Ada Admin", "email", "ada@example.org", "password", password, "again", "correct horse batery").wants(422).has("not the same")
	s.admin("government")
	b.get("/login/forgotten").ok().has(`href="research-participants:new-password"`).has("Touch ID")
}
