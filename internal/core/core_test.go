package core

import (
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

var rewrite = flag.Bool("update", false, "rewrite docs/controls.md")

// The published test vectors for SHA-1 in RFC 6238, cut to six digits.
func TestTOTPVectors(t *testing.T) {
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	for at, want := range map[int64]string{59: "287082", 1111111109: "081804", 1234567890: "005924", 20000000000: "353130"} {
		if got := TOTPCode(secret, time.Unix(at, 0)); got != want {
			t.Errorf("at %d: got %s, want %s", at, got, want)
		}
	}
}

func TestCiphertextIsBoundToItsRecord(t *testing.T) {
	k, err := NewKeys(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	sealed := k.Seal("participant:1", "secret")
	if got, err := k.Open("participant:1", sealed); err != nil || got != "secret" {
		t.Fatalf("got %q, %v", got, err)
	}
	if _, err := k.Open("participant:2", sealed); err == nil {
		t.Error("a value moved to another record still opened")
	}
}

// Every preset value must be valid, and no preset may be stricter than government.
func TestPresets(t *testing.T) {
	strictness := map[string]int{Off: 0, Approve: 1, Allow: 2, On: 2, "never": 2, "network": 1, "always": 0}
	safeguards := []string{"require_ethics", "require_gatekeeper", "require_consent", "incentive_approval", "ai_local_only", "ai_require_consent"}
	levels := map[string]int{"government": 0, "standard": 1, "permissive": 2}
	for _, c := range Controls {
		for i, v := range c.Preset {
			if err := c.Check(v); err != nil {
				t.Errorf("%s, %s: %v", c.Key, Presets[i].Key, err)
			}
			if len(c.Options) == 0 {
				continue
			}
			if c.Where == 0 {
				t.Errorf("%s does not say where it applies", c.Key)
			}
			first, now := strictness[c.Preset[0]]+levels[c.Preset[0]], strictness[v]+levels[v]
			if slices.Contains(safeguards, c.Key) {
				first, now = -first, -now
			}
			if now < first {
				t.Errorf("%s is stricter in %s than in government", c.Key, Presets[i].Key)
			}
		}
	}
	if got := (Policy{}).PresetName(Kit | Outside | InStudy); got != "government" {
		t.Errorf("an empty policy is %s, want the strictest", got)
	}
	if got := (Policy{"ai_enabled": "maybe"}).Get("ai_enabled"); got != Off {
		t.Errorf("a damaged value read as %s, want off", got)
	}
}

func places(w Where) string {
	var out []string
	for i, name := range []string{"Kit", "People", "Study"} {
		if w&(1<<i) != 0 {
			out = append(out, name)
		}
	}
	return strings.Join(out, ", ")
}

// Which way each kind of control loosens, for a copied study held to a limit.
func TestLooser(t *testing.T) {
	for _, x := range []struct {
		key, v, limit string
		want          bool
	}{
		{"public_forms", On, Off, true}, {"public_forms", Off, On, false},
		{"require_ethics", Off, On, true}, {"require_ethics", On, Off, false},
		{"ai_write_studies", Allow, Approve, true}, {"ai_write_studies", Off, Approve, false},
		{"rest_days", "10", "30", true}, {"rest_days", "60", "30", false},
		{"retention_months", "36", "12", true}, {"retention_months", "6", "12", false},
		{"ai_read_notes", On, Off, true}, {"reminder_hours", "48", "24", false},
	} {
		if got := control(x.key).looser(x.v, x.limit); got != x.want {
			t.Errorf("%s: %s looser than %s = %v", x.key, x.v, x.limit, got)
		}
	}
}

// docs/controls.md is written from the code, so the two cannot disagree.
func TestControlsDocument(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Data and AI controls\n\nEach control is set in one or more places.\n\n- **Kit**: the program, accounts and AI connections. An administrator sets these in Settings.\n- **People**: the list of people and the panels, which every study shares. An administrator sets these in Settings.\n- **Study**: each study has its own. Whoever starts the study chooses how strict it is, and an administrator can then change each control.\n\nA study can never open more of someone's own record to AI than the setting for people allows.\nEach preset is a starting point, and every control can then be changed on its own. Each change is recorded in the audit log.\n\nThis page is generated: run `go test ./internal/core -run Controls -update`.\n\n")
	for _, p := range Presets {
		fmt.Fprintf(&b, "- **%s** (`%s`). %s\n", p.Label, p.Key, p.Help)
	}
	for _, g := range Groups {
		fmt.Fprintf(&b, "\n## %s\n\n| Control | Set for | Government | Standard | Permissive | What it does |\n| --- | --- | --- | --- | --- | --- |\n", g)
		for _, c := range Controls {
			if c.Group == g {
				fmt.Fprintf(&b, "| %s<br>`%s` | %s | %s | %s | %s | %s |\n", c.Label, c.Key, places(c.Where), c.Preset[0], c.Preset[1], c.Preset[2], c.Help)
			}
		}
	}
	const path = "../../docs/controls.md"
	if *rewrite {
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != b.String() {
		t.Errorf("docs/controls.md is out of date (%v); run this test with -update", err)
	}
}

func TestMonthOn(t *testing.T) {
	for in, want := range map[string]string{"2026-01-31": "2026-02-28", "2028-01-30": "2028-02-29", "2026-12-31": "2027-01-31", "2026-03-31": "2026-04-30", "2026-05-14": "2026-06-14"} {
		d, _ := time.Parse("2006-01-02", in)
		if got := monthOn(d).Format("2006-01-02"); got != want {
			t.Errorf("a month after %s is %s, want %s", in, got, want)
		}
	}
}
