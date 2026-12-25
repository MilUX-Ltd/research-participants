package acceptance

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// AT-17: a later refusal of AI processing overrides an earlier agreement in a study.
func TestLaterAIRefusalWins(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	study := b.readyStudy("Change of mind")
	b.participant("name", "Mina Mind", "email", "mina@example.org", "role", "Signaller")
	b.post(study+"/people", "participant", "P-0001").ok()
	b.post(study+"/people/1/consent", "version", "1", "method", "in person", "s1", "yes", "s2", "yes", "signature", "Mina Mind").ok()
	a := s.assistant(b.token())
	args := map[string]any{"study": "S-001"}
	if out := a.must("list_study_people", args); !strings.Contains(out, "Signaller") {
		t.Fatalf("someone who agreed to AI is missing: %s", out)
	}
	b.post("/participants/1/edit", "name", "Mina Mind", "email", "mina@example.org", "role", "Signaller", "ai_ok", "no").ok()
	for _, tool := range []string{"list_study_people", "consent_register", "research_pack"} {
		if out := a.must(tool, args); strings.Contains(out, "P-0001") {
			t.Errorf("%s still shows someone who has since refused: %s", tool, out)
		}
	}
}

// AT-18: a researcher cannot use a screener to open the record of someone they may not see.
func TestScreenerDoesNotWidenAccess(t *testing.T) {
	s := start(t)
	admin := s.admin("government")
	admin.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	hidden := admin.participant("name", "Hidden Person", "email", "hidden@example.org", "notes", "Private note")
	rae := s.login("rae@example.org")
	study := rae.readyStudy("Raes own")
	rae.post(study+"/screener/fill", "name", "Guess", "email", "hidden@example.org", "q1", "Weekly").wants(422)
	rae.get(hidden).wants(404)
	rae.post(study+"/screener/fill", "name", "New Person", "email", "new@example.org", "q1", "Weekly").ok().has("New Person", "Qualifies")
}

// AT-19: when an administrator approves a researcher's suggested study, the researcher can work on it.
func TestApprovedStudyBelongsToWhoAsked(t *testing.T) {
	s := start(t)
	admin := s.admin("standard")
	admin.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	rae := s.login("rae@example.org")
	s.assistant(rae.token()).must("create_study", map[string]any{"title": "Asked for", "purpose": "Because"})
	admin.post("/proposals/1", "decision", "approve").ok()
	rae.get("/studies").ok().has("Asked for")
}

// AT-20: resetting a password also cuts off that person's assistants.
func TestPasswordResetEndsConnections(t *testing.T) {
	s := start(t)
	admin := s.admin("standard")
	admin.post("/users", "name", "Rae", "email", "rae@example.org", "password", password, "role", "researcher").ok()
	token := s.login("rae@example.org").token()
	s.assistant(token)
	admin.post("/users/2", "do", "password", "value", "another long password").ok()
	if _, err := s.connect(token); err == nil {
		t.Error("the assistant could still connect")
	}
}

func authenticator(secret string) string {
	key, _ := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(secret)
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(time.Now().Unix()/30))
	h := hmac.New(sha1.New, key)
	h.Write(msg[:])
	sum := h.Sum(nil)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(sum[sum[19]&15:])&0x7fffffff%1_000_000)
}

// AT-21: on a networked server a password alone opens nothing, and a code works once.
func TestSecondStep(t *testing.T) {
	s := start(t)
	b := s.admin("government")
	b.post("/policy/controls", "mfa", "always").ok()
	first := b.get("/participants").ok()
	if first.path != "/login/code" {
		t.Fatalf("a password alone reached %s", first.path)
	}
	code := authenticator(first.find(`class="mono">([A-Z2-7]{32})<`))
	b.post("/login/code", "code", "000000").wants(422)
	b.post("/login/code", "code", code).ok()
	if got := b.get("/participants").ok(); got.path != "/participants" {
		t.Fatalf("still asked for a code at %s", got.path)
	}
	other := s.login("ada@example.org")
	other.post("/login/code", "code", code).wants(422)
	if got := other.get("/participants"); got.path != "/login/code" {
		t.Errorf("a used code opened %s", got.path)
	}
}

// AT-22: an assistant that starts the program itself gets the same tools, and
// loses them the moment AI is switched off.
func TestStdioConnector(t *testing.T) {
	s := start(t)
	b := s.admin("standard")
	c := exec.Command(program, "mcp")
	c.Env = append(os.Environ(), "PARTICIPANTS_DATA="+s.dir, "PARTICIPANTS_TOKEN="+b.token())
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	session, err := client.Connect(context.Background(), &mcp.CommandTransport{Command: c}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	a := &assistant{t, session}
	if tools := a.tools(); !strings.Contains(tools, " research_pack ") {
		t.Fatalf("tools offered: %s", tools)
	}
	a.must("list_studies", nil)
	b.post("/policy", "preset", "government").ok()
	if _, failed := a.call("list_studies", nil); !failed {
		t.Error("an open connection survived AI being switched off")
	}
}
