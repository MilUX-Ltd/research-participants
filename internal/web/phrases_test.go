package web

import (
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/milux-ltd/research-participants/internal/lang"
)

// Every phrase on a participant's page must be in the Welsh file, which is also
// the list that other languages are checked against.
func TestPhrasesAreListed(t *testing.T) {
	cy := lang.Load(t.TempDir()).Get("cy")
	used := map[string]bool{}
	names, _ := fs.Glob(templateFS, "templates/*.html")
	call := regexp.MustCompile(`\.T "([^"]+)"`)
	for _, n := range names {
		b, err := templateFS.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range call.FindAllStringSubmatch(string(b), -1) {
			used[m[1]] = true
		}
	}
	for s := range used {
		if cy.Phrases[s] == "" {
			t.Errorf("%q is on a page but not in cy.json", s)
		}
	}
	// The rest are messages, which must match the code word for word.
	code := ""
	for _, f := range []string{"web.go", "routes.go", "../core/fieldwork.go", "../core/studies.go", "../core/participants.go", "../core/surveys.go", "../core/panels.go"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		code += string(b)
	}
	for s := range cy.Phrases {
		if !used[s] && !strings.Contains(code, `"`+s) {
			t.Errorf("%q is in cy.json but nothing uses it", s)
		}
	}
}
