package acceptance

import (
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// unlock runs what the Mac app runs once Touch ID or the Mac password has passed.
func (s *server) unlock() (link, said string) {
	s.t.Helper()
	cmd := exec.Command(program, "unlock")
	cmd.Env = append(os.Environ(), "PARTICIPANTS_DATA="+s.dir, "PARTICIPANTS_ADDR="+strings.TrimPrefix(s.url, "http://"))
	out, _ := cmd.CombinedOutput()
	return regexp.MustCompile(regexp.QuoteMeta(s.url) + `/login/unlock/[\w-]+`).FindString(string(out)), string(out)
}

const unlockButton = `href="research-participants:unlock"`

// AT-50: someone can open the Mac app with Touch ID once they have linked their own
// account with its password and an administrator allows it, and not otherwise.
func TestUnlockWithTouchID(t *testing.T) {
	s := start(t, "PARTICIPANTS_APP_PATH="+t.TempDir())
	b := s.admin("permissive")
	b.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	s.browser().get("/login").ok().lacks(unlockButton)
	if link, said := s.unlock(); link != "" {
		t.Fatalf("unlocked before anyone turned it on: %s", said)
	}
	rae := s.login("rae@example.org")
	rae.get("/account").ok().has("An administrator has not allowed")
	rae.post("/account/unlock", "do", "on", "password", password, "allow", "on").wants(403)

	b.post("/account/unlock", "do", "on", "password", "wrong", "allow", "on").wants(422).has("password is not right")
	s.browser().get("/login").ok().lacks(unlockButton)
	b.post("/account/unlock", "do", "on", "password", password, "allow", "on").ok().has("Stop using Touch ID")
	b.get("/audit").ok().has("mac_unlock").has("user.unlock_on")

	v := s.browser()
	v.get("/login").ok().has(unlockButton).lacks("ada@example.org")
	link, said := s.unlock()
	if link == "" {
		t.Fatal(said)
	}
	v.get(link).ok().lacks("Sign in to")
	v.get("/audit").ok().has("signin.unlock")
	s.browser().get(link).has("Sign in to")

	// One account at a time, so a second person takes it over.
	rae.post("/account/unlock", "do", "on", "password", password).ok()
	b.get("/account").ok().lacks("Stop using Touch ID")
	link, _ = s.unlock()
	r := s.browser()
	r.get(link).ok()
	r.get("/audit").wants(403)

	// A waiting link is worth nothing once the administrator says no.
	link, _ = s.unlock()
	b.post("/policy/controls", "mac_unlock", "off").ok()
	s.browser().get(link).has("Sign in to")
	if link, _ := s.unlock(); link != "" {
		t.Error("unlocked with the control off")
	}
	b.post("/policy/controls", "mac_unlock", "on").ok()

	// Resetting someone's password also ends their unlocking.
	b.post("/users/2", "do", "password", "value", newPassword).ok()
	if link, _ := s.unlock(); link != "" {
		t.Error("unlocked after a password reset")
	}
}

// AT-51: unlocking is not a second step, and only the Mac app offers it.
func TestUnlockKeepsTheSecondStep(t *testing.T) {
	s := start(t, "PARTICIPANTS_APP_PATH="+t.TempDir())
	b := s.admin("government")
	b.post("/account/unlock", "do", "on", "password", password, "allow", "on").ok()
	b.post("/policy/controls", "mfa", "always").ok()
	link, _ := s.unlock()
	if p := s.browser().get(link); p.path != "/login/code" {
		t.Errorf("unlocking alone reached %s", p.path)
	}

	other := start(t)
	c := other.admin("government")
	c.get("/account").ok().lacks("Touch ID")
	c.post("/account/unlock", "do", "on", "password", password, "allow", "on").wants(404)
}
