// Package lang holds the words of the pages participants see, in languages
// other than English. The English text is the key, so pages stay readable.
package lang

import (
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

//go:embed cy.json
var builtin embed.FS

type Language struct {
	Code    string            `json:"code"` // such as cy, or pt-BR
	Name    string            `json:"name"` // in the language itself
	Dir     string            `json:"dir,omitempty"`
	Days    []string          `json:"days"`   // from Sunday
	Months  []string          `json:"months"` // from January
	Moment  string            `json:"moment"` // how a date and time are written
	Phrases map[string]string `json:"words"`
}

var English = &Language{Code: "en", Name: "English"}

// Tag is the value for an HTML lang attribute.
func (l *Language) Tag() string {
	if l.Code == "en" {
		return "en-GB"
	}
	return l.Code
}

// T gives a phrase in this language, or the English if there is none.
func (l *Language) T(s string) string {
	if v := l.Phrases[s]; v != "" {
		return v
	}
	return s
}

// Problem translates an error message. Some end with the text of a question,
// which comes from the study's own translations.
func (l *Language) Problem(s string, own map[string]string) string {
	if _, ok := l.Phrases[s]; ok {
		return l.T(s)
	}
	if head, tail, ok := strings.Cut(s, ": "); ok {
		if v := own[tail]; v != "" {
			tail = v
		}
		return l.T(head) + ": " + tail
	}
	return s
}

// When writes out a date and time in full.
func (l *Language) When(t time.Time) string {
	if len(l.Days) != 7 || len(l.Months) != 12 {
		return t.Format("Monday 2 January 2006 at 15:04")
	}
	return strings.NewReplacer("{weekday}", l.Days[t.Weekday()], "{day}", fmt.Sprint(t.Day()), "{month}", l.Months[t.Month()-1],
		"{year}", fmt.Sprint(t.Year()), "{time}", t.Format("15:04")).Replace(l.Moment)
}

var codeRE = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

func parse(b []byte, need map[string]string) (*Language, error) {
	var l Language
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	if !codeRE.MatchString(l.Code) || l.Code == "en" || l.Name == "" || l.Dir != "" && l.Dir != "ltr" && l.Dir != "rtl" {
		return nil, fmt.Errorf("needs a code such as fr, a name, and a dir of ltr or rtl")
	}
	if len(l.Days) != 7 || len(l.Months) != 12 || slices.Contains(l.Days, "") || slices.Contains(l.Months, "") || !strings.Contains(l.Moment, "{time}") || !strings.Contains(l.Moment, "{day}") || !strings.Contains(l.Moment, "{month}") {
		return nil, fmt.Errorf("needs seven days, twelve months, and a moment with {day}, {month} and {time}")
	}
	for k := range need {
		if strings.TrimSpace(l.Phrases[k]) == "" {
			return nil, fmt.Errorf("has no words for %q", k)
		}
	}
	return &l, nil
}

type Set struct{ others []*Language }

func welsh() *Language {
	b, err := builtin.ReadFile("cy.json")
	if err != nil {
		panic(err)
	}
	l, err := parse(b, nil)
	if err != nil {
		panic(err)
	}
	return l
}

// Load reads the languages that come with the kit, then any in dir. A file with
// gaps is left out, and one with the same code as a built-in language replaces it.
func Load(dir string) *Set {
	cy := welsh()
	found := map[string]*Language{cy.Code: cy}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		var l *Language
		if err == nil {
			l, err = parse(b, cy.Phrases)
		}
		if err != nil {
			log.Printf("language file %s is not used: %v", f, err)
			continue
		}
		found[l.Code] = l
	}
	s := &Set{}
	for _, code := range slices.Sorted(maps.Keys(found)) {
		s.others = append(s.others, found[code])
	}
	return s
}

// Others lists every language except English.
func (s *Set) Others() []*Language { return s.others }

// Get finds a language, or gives English.
func (s *Set) Get(code string) *Language {
	for _, l := range s.others {
		if l.Code == code {
			return l
		}
	}
	return English
}

// Blank is a file for someone to translate.
func Blank() string {
	l := Language{Dir: "ltr", Days: []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"},
		Months: []string{"January", "February", "March", "April", "May", "June", "July", "August", "September", "October", "November", "December"},
		Moment: "{weekday} {day} {month} {year} at {time}", Phrases: map[string]string{}}
	for k := range welsh().Phrases {
		l.Phrases[k] = ""
	}
	b, _ := json.MarshalIndent(l, "", "  ")
	return string(b)
}
