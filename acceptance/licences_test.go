package acceptance

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// AT-40: every library inside the program is listed with its licence, at the
// version that is used. The libraries differ between systems, so this looks at
// each one we publish for, whichever it runs on.
func TestThirdPartyLicences(t *testing.T) {
	b, err := os.ReadFile("../THIRD_PARTY.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	for _, system := range []string{"linux/amd64", "linux/arm64", "darwin/amd64", "darwin/arm64", "windows/amd64"} {
		t.Run(system, func(t *testing.T) {
			goos, arch, _ := strings.Cut(system, "/")
			cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{end}}{{end}}", "../cmd/participants")
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+goos, "GOARCH="+arch)
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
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
		})
	}
}
