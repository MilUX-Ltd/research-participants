package acceptance

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// AT-40: every library inside the program is listed with its licence, at the
// version that is used.
func TestThirdPartyLicences(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{end}}{{end}}", "../cmd/participants").Output()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("../THIRD_PARTY.md")
	if err != nil {
		t.Fatal(err)
	}
	doc, seen := string(b), map[string]bool{}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		name, version, ok := strings.Cut(line, " ")
		if !ok || seen[name] {
			continue
		}
		seen[name] = true
		if !strings.Contains(doc, "| "+name+" | "+version+" |") || !strings.Contains(doc, "\n## "+name+"\n") {
			t.Errorf("THIRD_PARTY.md does not have %s %s with its licence", name, version)
		}
	}
	if len(seen) < 10 {
		t.Errorf("only %d libraries found", len(seen))
	}
}
