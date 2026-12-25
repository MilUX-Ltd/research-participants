package core

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Everything an assistant can reach goes through this file. Reads return the
// view types below, which have no field for a signature, a link, or an answer
// to a sensitive question. Changes go through Suggest.

// AIParticipant is the pseudonymous view. Identity fields are filled in only
// when an administrator has turned on the matching control.
type AIParticipant struct {
	Participant string   `json:"participant"`
	Role        string   `json:"role,omitempty"`
	Affiliation string   `json:"affiliation,omitempty"`
	Region      string   `json:"region,omitempty"`
	Tags        string   `json:"tags,omitempty"`
	Status      string   `json:"status"`
	Studies     []string `json:"studies,omitempty"`
	Name        string   `json:"name,omitempty"`
	Email       string   `json:"email,omitempty"`
	Phone       string   `json:"phone,omitempty"`
	AccessNeeds string   `json:"access_needs,omitempty"`
	Notes       string   `json:"notes,omitempty"`
}

type AIPerson struct {
	AIParticipant
	Stage   string   `json:"stage"`
	Outcome string   `json:"screener_outcome,omitempty"`
	Consent string   `json:"consent,omitempty"`
	Answers []Answer `json:"answers,omitempty"`
}

type AIStudy struct {
	Study     string   `json:"study"`
	Title     string   `json:"title"`
	Purpose   string   `json:"purpose"`
	Method    string   `json:"method,omitempty"`
	Status    string   `json:"status"`
	Target    int      `json:"target"`
	People    int64    `json:"people"`
	TookPart  int64    `json:"took_part"`
	Questions []string `json:"screener_questions,omitempty"`
	StillToDo []string `json:"needed_before_recruiting,omitempty"`
}

type AIConsent struct {
	Participant  string `json:"participant"`
	Version      int    `json:"form_version"`
	Status       string `json:"status"`
	AIProcessing string `json:"ai_processing"`
	Decided      string `json:"decided"`
}

type AISession struct {
	Session     int64  `json:"session"`
	StartsAt    string `json:"starts_at"`
	Minutes     int    `json:"minutes"`
	Location    string `json:"location,omitempty"`
	Status      string `json:"status"`
	Participant string `json:"participant,omitempty"`
}

type AIIncentive struct {
	Participant string `json:"participant"`
	Amount      string `json:"amount"`
	Kind        string `json:"kind"`
	Status      string `json:"status"`
}

type AIMessage struct {
	Participant string `json:"participant"`
	Subject     string `json:"subject"`
	Body        string `json:"body"`
	Status      string `json:"status"`
}

// Withheld tells an assistant that its view is partial, without saying who is missing.
type Withheld struct {
	Count int `json:"withheld" jsonschema:"how many people are left out because they have not agreed to AI processing"`
}

var errAIStudy = UserErr("There is no study with that reference that is open to assistants")
var errAIPerson = UserErr("There is no participant with that reference that is available to assistants")

var errAIOff = UserErr("An administrator has switched this off for assistants")

// aiPolicy loads the policy for people outside any study and checks one read
// control. Pass "" for none.
func (a *App) aiPolicy(ctx context.Context, key string) (Policy, error) {
	p, err := a.Policy(ctx)
	if err != nil {
		return nil, err
	}
	if !p.On("ai_enabled") || key != "" && !p.On(key) {
		return nil, errAIOff
	}
	return p, nil
}

// aiStudy finds a study that is open to assistants, loads its rules, and checks
// one of its read controls. Pass "" for none.
func (a *App) aiStudy(ctx context.Context, who Actor, ref, key string) (Study, Policy, error) {
	id, err := ParseRef("S", ref)
	if err != nil {
		return Study{}, nil, err
	}
	s, err := a.Study(ctx, who, id)
	if errors.Is(err, ErrNotFound) {
		return Study{}, nil, errAIStudy
	}
	if err != nil {
		return Study{}, nil, err
	}
	p, err := a.StudyPolicy(ctx, id)
	if err != nil {
		return Study{}, nil, err
	}
	if !p.On("ai_enabled") {
		return Study{}, nil, errAIOff
	}
	if !s.openToAI(p) {
		return Study{}, nil, errAIStudy
	}
	if key != "" && !p.On(key) {
		return Study{}, nil, errAIOff
	}
	return s, p, nil
}

// openToAI needs both the study's rules and its team to allow AI.
func (s Study) openToAI(p Policy) bool { return s.AIAllowed && p.On("ai_in_study") }

// aiStudies keeps the studies that are open to assistants, with their rules.
func (a *App) aiStudies(ctx context.Context, list []Study) ([]Study, []Policy, error) {
	var open []Study
	var rules []Policy
	for _, s := range list {
		p, err := a.StudyPolicy(ctx, s.ID)
		if err != nil {
			return nil, nil, err
		}
		if s.openToAI(p) {
			open, rules = append(open, s), append(rules, p)
		}
	}
	return open, rules, nil
}

// aiPeople returns the people in a study an assistant may know about, and how many it may not.
func (a *App) aiPeople(ctx context.Context, who Actor, p Policy, studyID int64) (map[int64]Person, []Person, Withheld, error) {
	list, err := a.People(ctx, who, studyID)
	var w Withheld
	seen := map[int64]Person{}
	var out []Person
	for _, x := range list {
		if x.AIVisible(p) {
			seen[x.ID] = x
			out = append(out, x)
		} else {
			w.Count++
		}
	}
	return seen, out, w, err
}

func aiView(p Policy, x Participant) AIParticipant {
	v := AIParticipant{Participant: x.Ref(), Status: x.Status}
	if p.On("ai_read_profile") {
		v.Role, v.Affiliation, v.Region, v.Tags = x.Role, x.Affiliation, x.Region, x.Tags
	}
	if p.On("ai_read_contact") {
		v.Name, v.Email, v.Phone = x.Name, x.Email, x.Phone
	}
	if p.On("ai_read_notes") {
		v.AccessNeeds, v.Notes = x.AccessNeeds, x.Notes
	}
	return v
}

func (a *App) AIStudies(ctx context.Context, who Actor) ([]AIStudy, error) {
	if _, err := a.aiPolicy(ctx, ""); err != nil {
		return nil, err
	}
	list, err := a.Studies(ctx, who)
	if err != nil {
		return nil, err
	}
	list, _, err = a.aiStudies(ctx, list)
	out := []AIStudy{}
	for _, s := range list {
		out = append(out, aiStudyView(s))
	}
	return out, err
}

func aiStudyView(s Study) AIStudy {
	return AIStudy{Study: s.Ref(), Title: s.Title, Purpose: s.Purpose, Method: s.Method, Status: s.Status, Target: s.Target, People: s.People, TookPart: s.TookPart}
}

func (a *App) AIStudy(ctx context.Context, who Actor, ref string) (AIStudy, error) {
	s, _, err := a.aiStudy(ctx, who, ref, "")
	if err != nil {
		return AIStudy{}, err
	}
	v := aiStudyView(s)
	qs, err := a.Questions(ctx, s.ID)
	if err != nil {
		return v, err
	}
	for _, q := range qs {
		v.Questions = append(v.Questions, q.Label)
	}
	v.StillToDo, err = a.Gaps(ctx, s)
	return v, err
}

func (a *App) AIParticipants(ctx context.Context, who Actor, search string) ([]AIParticipant, Withheld, error) {
	var w Withheld
	p, err := a.aiPolicy(ctx, "ai_read_profile")
	if err != nil {
		return nil, w, err
	}
	list, err := a.Participants(ctx, who, "", "")
	if err != nil {
		return nil, w, err
	}
	out := []AIParticipant{}
	words := strings.Fields(strings.ToLower(search))
	for _, x := range list {
		if !(Person{Participant: x}).AIVisible(p) {
			w.Count++
			continue
		}
		v := aiView(p, x)
		// Search only what the assistant may see, so a query cannot confirm a hidden name.
		hay, _ := json.Marshal(v)
		match := true
		for _, word := range words {
			match = match && strings.Contains(strings.ToLower(string(hay)), word)
		}
		if match {
			out = append(out, v)
		}
	}
	return out, w, nil
}

func (a *App) AIParticipant(ctx context.Context, who Actor, ref string) (AIParticipant, error) {
	p, err := a.aiPolicy(ctx, "ai_read_profile")
	if err != nil {
		return AIParticipant{}, err
	}
	id, err := ParseRef("P", ref)
	if err != nil {
		return AIParticipant{}, err
	}
	x, err := a.Participant(ctx, who, id)
	if errors.Is(err, ErrNotFound) || err == nil && !(Person{Participant: x}).AIVisible(p) {
		return AIParticipant{}, errAIPerson
	}
	if err != nil {
		return AIParticipant{}, err
	}
	v := aiView(p, x)
	studies, err := a.ParticipantStudies(ctx, who, id)
	if err != nil {
		return v, err
	}
	studies, _, err = a.aiStudies(ctx, studies)
	for _, s := range studies {
		v.Studies = append(v.Studies, s.Ref())
	}
	return v, err
}

func (a *App) AIStudyPeople(ctx context.Context, who Actor, ref string) ([]AIPerson, Withheld, error) {
	var w Withheld
	s, p, err := a.aiStudy(ctx, who, ref, "ai_read_profile")
	if err != nil {
		return nil, w, err
	}
	_, list, w, err := a.aiPeople(ctx, who, p, s.ID)
	out := []AIPerson{}
	for _, x := range list {
		v := AIPerson{AIParticipant: aiView(p, x.Participant), Stage: x.Stage, Outcome: x.Outcome}
		if p.On("ai_read_consent") {
			v.Consent = x.Consent
		}
		if p.On("ai_read_screener") {
			for _, ans := range x.Answers {
				if !ans.Sensitive {
					v.Answers = append(v.Answers, ans)
				}
			}
		}
		out = append(out, v)
	}
	return out, w, err
}

func (a *App) AIConsents(ctx context.Context, who Actor, ref string) ([]AIConsent, Withheld, error) {
	var w Withheld
	s, p, err := a.aiStudy(ctx, who, ref, "ai_read_consent")
	if err != nil {
		return nil, w, err
	}
	seen, _, w, err := a.aiPeople(ctx, who, p, s.ID)
	if err != nil {
		return nil, w, err
	}
	list, err := a.Consents(ctx, who, s.ID)
	out := []AIConsent{}
	for _, c := range list {
		if _, ok := seen[c.Participant]; ok {
			out = append(out, AIConsent{c.Ref(), c.Version, c.Status, c.AI, c.DecidedAt})
		}
	}
	return out, w, err
}

func (a *App) AISessions(ctx context.Context, who Actor, ref string) ([]AISession, error) {
	s, p, err := a.aiStudy(ctx, who, ref, "ai_read_sessions")
	if err != nil {
		return nil, err
	}
	seen, _, _, err := a.aiPeople(ctx, who, p, s.ID)
	if err != nil {
		return nil, err
	}
	list, err := a.Slots(ctx, who, s.ID)
	out := []AISession{}
	for _, x := range list {
		v := AISession{Session: x.ID, StartsAt: x.StartsAt, Minutes: x.Minutes, Location: x.Location, Status: x.Status}
		if x.Participant.Valid {
			if _, ok := seen[x.Participant.Int64]; ok {
				v.Participant = x.Ref()
			} else {
				v.Participant = "withheld"
			}
		}
		out = append(out, v)
	}
	return out, err
}

func (a *App) AIIncentives(ctx context.Context, who Actor, ref string) ([]AIIncentive, error) {
	s, p, err := a.aiStudy(ctx, who, ref, "ai_read_incentives")
	if err != nil {
		return nil, err
	}
	seen, _, _, err := a.aiPeople(ctx, who, p, s.ID)
	if err != nil {
		return nil, err
	}
	list, err := a.Incentives(ctx, who, s.ID)
	out := []AIIncentive{}
	for _, x := range list {
		if _, ok := seen[x.Participant]; ok {
			out = append(out, AIIncentive{x.Ref(), x.Amount(), x.Kind, x.Status})
		}
	}
	return out, err
}

func (a *App) AIMessages(ctx context.Context, who Actor, ref string) ([]AIMessage, error) {
	s, p, err := a.aiStudy(ctx, who, ref, "ai_read_messages")
	if err != nil {
		return nil, err
	}
	seen, _, _, err := a.aiPeople(ctx, who, p, s.ID)
	if err != nil {
		return nil, err
	}
	list, err := a.Messages(ctx, who, s.ID)
	out := []AIMessage{}
	for _, m := range list {
		if _, ok := seen[m.Participant]; ok {
			out = append(out, AIMessage{m.Ref(), m.Subject, m.Body, m.Status})
		}
	}
	return out, err
}

type File struct {
	Path string `json:"path"`
	Body string `json:"body"`
}

const packReadme = `# %s %s

A pseudonymised pack for analysis. It holds participant numbers, never names.
The key that links a number to a person stays in the participant kit. Do not
add names here, and do not join this pack to any list of names.

- participants/ has one page for each person, for a researcher or research agent to file notes against.
- consent-register.csv says what each person agreed to. Where ai_processing is
  not "yes", keep that person's material away from AI tools and code it by hand.
- sessions.csv lists the sessions.
- surveys/ has a CSV file for each survey with answers. Answers to sensitive
  questions are left out. Free text can still hold a name, so check it first.

Pseudonymised data is still personal data. In a small group, a role and an
affiliation can be enough to recognise someone.

%s`

// ResearchPack builds the pseudonymised hand-over to an analysis tool or an
// agentic research service. An assistant gets the same pack with people who
// have not agreed to AI left out; a person gets everyone, clearly marked.
func (a *App) ResearchPack(ctx context.Context, who Actor, ref string) ([]File, error) {
	var policy Policy
	var s Study
	var err error
	ai := who.Via == ViaMCP
	if ai {
		s, policy, err = a.aiStudy(ctx, who, ref, "ai_read_profile")
	} else {
		var id int64
		if id, err = ParseRef("S", ref); err != nil {
			return nil, err
		}
		s, err = a.Study(ctx, who, id)
	}
	if err != nil {
		return nil, err
	}
	people, err := a.People(ctx, who, s.ID)
	if err != nil {
		return nil, err
	}
	register := [][]string{{"participant", "consent", "form_version", "ai_processing", "decided"}}
	sessions := [][]string{{"session", "participant", "starts_at", "minutes", "status"}}
	consents, err := a.Consents(ctx, who, s.ID)
	if err != nil {
		return nil, err
	}
	latest := map[int64]ConsentView{}
	for i := len(consents) - 1; i >= 0; i-- {
		latest[consents[i].Participant] = consents[i]
	}
	var files []File
	left := 0
	included := map[int64]bool{}
	for _, x := range people {
		if x.Status == "erased" || ai && !x.AIVisible(policy) {
			left++
			continue
		}
		included[x.ID] = true
		// The pack marks real agreement, whatever this kit's own policy allows.
		agreed := "no"
		if x.AIVisible(Policy{"ai_require_consent": On}) {
			agreed = "yes"
		}
		files = append(files, File{"participants/" + x.Ref() + ".md", fmt.Sprintf(
			"---\ntype: participant\nid: %s\nstudy: %s\nrole: %q\naffiliation: %q\nregion: %q\nstage: %s\nconsent: %s\nai_processing: %s\n---\n\n# %s\n\n## Observations\n",
			x.Ref(), s.Ref(), x.Role, x.Affiliation, x.Region, x.Stage, orNone(x.Consent), agreed, x.Ref())})
		c := latest[x.ID]
		version := ""
		if c.Version > 0 {
			version = fmt.Sprint(c.Version)
		}
		register = append(register, []string{x.Ref(), orNone(x.Consent), version, agreed, c.DecidedAt})
	}
	note := ""
	if ai && left > 0 {
		note = fmt.Sprintf("%d people are left out because they have not agreed to AI processing.\n", left)
	}
	files = append([]File{{"README.md", fmt.Sprintf(packReadme, s.Ref(), s.Title, note)}}, files...)
	if !ai || policy.On("ai_read_consent") {
		files = append(files, File{"consent-register.csv", toCSV(register)})
	}
	if !ai || policy.On("ai_read_sessions") {
		slots, err := a.Slots(ctx, who, s.ID)
		if err != nil {
			return nil, err
		}
		for _, x := range slots {
			if x.Participant.Valid && included[x.Participant.Int64] {
				sessions = append(sessions, []string{fmt.Sprint(x.ID), x.Ref(), x.StartsAt, fmt.Sprint(x.Minutes), x.Status})
			}
		}
		files = append(files, File{"sessions.csv", toCSV(sessions)})
	}
	if !ai || policy.On("ai_read_surveys") {
		surveys, err := a.Surveys(ctx, who, s.ID)
		if err != nil {
			return nil, err
		}
		for _, v := range surveys {
			list, err := a.surveyAnswers(ctx, "r.survey_id=?", v.ID)
			if err != nil {
				return nil, err
			}
			list = slices.DeleteFunc(list, func(r SurveyAnswer) bool { return !included[r.Participant] })
			if len(list) == 0 {
				continue
			}
			qs, err := a.SurveyQuestions(ctx, v.ID)
			if err != nil {
				return nil, err
			}
			files = append(files, File{fmt.Sprintf("surveys/%d.csv", v.ID), surveyTable(qs, list, false)})
		}
	}
	return files, a.Log(ctx, who, "study.research_pack", s.Ref(), fmt.Sprintf("%d people", len(included)))
}

func orNone(s string) string {
	if s == "" {
		return "none recorded"
	}
	return s
}

func toCSV(rows [][]string) string {
	var b strings.Builder
	csv.NewWriter(&b).WriteAll(rows)
	return b.String()
}

// ChangeArgs holds the arguments of every change an assistant can ask for.
// Each action reads the fields it needs.
type ChangeArgs struct {
	Study        string   `json:"study,omitempty"`
	Participant  string   `json:"participant,omitempty"`
	Participants []string `json:"participants,omitempty"`
	Title        string   `json:"title,omitempty"`
	Purpose      string   `json:"purpose,omitempty"`
	Method       string   `json:"method,omitempty"`
	Target       int      `json:"target,omitempty"`
	Question     string   `json:"question,omitempty"`
	Kind         string   `json:"kind,omitempty"`
	Options      []string `json:"options,omitempty"`
	Accept       []string `json:"accept,omitempty"`
	Required     bool     `json:"required,omitempty"`
	Sensitive    bool     `json:"sensitive,omitempty"`
	Stage        string   `json:"stage,omitempty"`
	Session      int64    `json:"session,omitempty"`
	Starts       string   `json:"starts,omitempty"`
	Minutes      int      `json:"minutes,omitempty"`
	Location     string   `json:"location,omitempty"`
	Subject      string   `json:"subject,omitempty"`
	Body         string   `json:"body,omitempty"`
	Amount       string   `json:"amount,omitempty"`

	askedBy int64 // whose assistant suggested it, once approved
}

type change struct {
	control string // the policy control that governs it
	summary func(ChangeArgs) string
	run     func(ctx context.Context, a *App, who Actor, x ChangeArgs, studyID int64, pids []int64) error
}

var changes = map[string]change{
	"create_study": {"ai_write_studies", func(x ChangeArgs) string {
		return "Create a study called \"" + x.Title + "\", with the strictest rules"
	},
		func(ctx context.Context, a *App, who Actor, x ChangeArgs, _ int64, _ []int64) error {
			_, err := a.CreateStudy(ctx, who, Study{Title: x.Title, Purpose: x.Purpose, Method: x.Method, Target: x.Target, AskedBy: x.askedBy})
			return err
		}},
	"add_screener_question": {"ai_write_studies", func(x ChangeArgs) string { return "Add a screener question to " + x.Study + ": " + x.Question },
		func(ctx context.Context, a *App, who Actor, x ChangeArgs, id int64, _ []int64) error {
			return a.AddQuestion(ctx, who, Question{StudyID: id, Label: x.Question, Kind: x.Kind, Options: strings.Join(x.Options, "\n"), Accept: strings.Join(x.Accept, "\n"), Required: x.Required, Sensitive: x.Sensitive})
		}},
	"add_person": {"ai_write_recruitment", func(x ChangeArgs) string { return "Add " + x.Participant + " to " + x.Study },
		func(ctx context.Context, a *App, who Actor, x ChangeArgs, id int64, _ []int64) error {
			return a.AddPerson(ctx, who, id, x.Participant, false)
		}},
	"set_stage": {"ai_write_recruitment", func(x ChangeArgs) string { return "Move " + x.Participant + " in " + x.Study + " to " + Words(x.Stage) },
		func(ctx context.Context, a *App, who Actor, x ChangeArgs, id int64, pids []int64) error {
			return a.SetStage(ctx, who, id, pids[0], x.Stage)
		}},
	"create_session": {"ai_write_sessions", func(x ChangeArgs) string {
		return fmt.Sprintf("Create a %d minute session in %s at %s", x.Minutes, x.Study, x.Starts)
	},
		func(ctx context.Context, a *App, who Actor, x ChangeArgs, id int64, _ []int64) error {
			return a.AddSlot(ctx, who, id, x.Starts, x.Minutes, x.Location)
		}},
	"book_session": {"ai_write_sessions", func(x ChangeArgs) string {
		return fmt.Sprintf("Book %s into session %d of %s", x.Participant, x.Session, x.Study)
	},
		func(ctx context.Context, a *App, who Actor, x ChangeArgs, id int64, pids []int64) error {
			p, err := a.Person(ctx, who, id, pids[0])
			if err != nil {
				return err
			}
			return a.Book(ctx, who, p, x.Session)
		}},
	"draft_message": {"ai_write_messages", func(x ChangeArgs) string {
		return "Draft a message in " + x.Study + " to " + strings.Join(x.Participants, ", ") + "\n\n" + x.Subject + "\n\n" + x.Body
	},
		func(ctx context.Context, a *App, who Actor, x ChangeArgs, id int64, pids []int64) error {
			return a.DraftMessage(ctx, who, id, pids, x.Subject, x.Body, "en")
		}},
	"add_incentive": {"ai_write_incentives", func(x ChangeArgs) string {
		return "Record £" + strings.TrimPrefix(x.Amount, "£") + " (" + x.Kind + ") as due to " + x.Participant + " in " + x.Study
	},
		func(ctx context.Context, a *App, who Actor, x ChangeArgs, id int64, pids []int64) error {
			return a.AddIncentive(ctx, who, id, pids[0], x.Amount, x.Kind)
		}},
}

// ChangeLevel says how the rules outside studies treat an action: off, approve or allow.
func ChangeLevel(p Policy, action string) string { return p.Get(changes[action].control) }

// AIRules lists the rules of each study open to an actor's assistants, by reference.
func (a *App) AIRules(ctx context.Context, who Actor) (map[string]Policy, error) {
	list, err := a.Studies(ctx, who)
	if err != nil {
		return nil, err
	}
	list, rules, err := a.aiStudies(ctx, list)
	out := map[string]Policy{}
	for i, s := range list {
		out[s.Ref()] = rules[i]
	}
	return out, err
}

// parse turns references into ids, without checking access.
func (x ChangeArgs) parse(action string) (studyID int64, pids []int64, err error) {
	if action != "create_study" {
		if studyID, err = ParseRef("S", x.Study); err != nil {
			return
		}
	}
	refs := x.Participants
	if x.Participant != "" {
		refs = append([]string{x.Participant}, refs...)
	}
	for _, r := range refs {
		id, err := ParseRef("P", r)
		if err != nil {
			return 0, nil, err
		}
		pids = append(pids, id)
	}
	switch action {
	case "add_person", "set_stage", "book_session", "draft_message", "add_incentive":
		if len(pids) == 0 {
			err = UserErr("Name a participant")
		}
	}
	return
}

// Suggest carries out an assistant's change, or holds it for a person, as policy
// says. It returns a sentence for the assistant.
func (a *App) Suggest(ctx context.Context, who Actor, action string, x ChangeArgs) (string, error) {
	c, ok := changes[action]
	if !ok || who.Via != ViaMCP {
		return "", ErrForbidden
	}
	outside, err := a.aiPolicy(ctx, "")
	if err != nil {
		return "", err
	}
	studyID, pids, err := x.parse(action)
	if err != nil {
		return "", err
	}
	p := outside
	if action != "create_study" {
		if _, p, err = a.aiStudy(ctx, who, x.Study, ""); err != nil {
			return "", err
		}
	}
	level := p.Get(c.control)
	if level == Off {
		return "", errAIOff
	}
	if action != "create_study" {
		seen, _, _, err := a.aiPeople(ctx, who, p, studyID)
		if err != nil {
			return "", err
		}
		for _, id := range pids {
			if _, ok := seen[id]; ok {
				continue
			}
			if action != "add_person" {
				return "", errAIPerson
			}
			v, err := a.Participant(ctx, who, id)
			if errors.Is(err, ErrNotFound) || err == nil && !(Person{Participant: v}).AIVisible(outside) {
				return "", errAIPerson
			}
			if err != nil {
				return "", err
			}
		}
	}
	if level == Allow {
		if err := c.run(ctx, a, who, x, studyID, pids); err != nil {
			return "", err
		}
		return "Done. " + strings.SplitN(c.summary(x), "\n", 2)[0] + ".", nil
	}
	n, err := count(ctx, a.DB, "SELECT count(*) AS n FROM proposals WHERE user_id=? AND status='waiting'", who.UserID)
	if err != nil {
		return "", err
	}
	if n >= 200 {
		return "", UserErr("200 suggestions are already waiting. Ask the person to review them first.")
	}
	args, _ := json.Marshal(x)
	var id int64
	err = a.tx(ctx, func(tx *sql.Tx) error {
		var err error
		id, err = insert(ctx, tx, "INSERT INTO proposals(user_id,assistant,action,args_enc,summary_enc,created_at) VALUES(?,?,?,?,?,?)",
			who.UserID, who.Assistant, action, a.Keys.Seal("proposal", string(args)), a.Keys.Seal("proposal", clean(c.summary(x), 30000)), now())
		if err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "suggestion.create", fmt.Sprintf("suggestion %d", id), action)
	})
	return fmt.Sprintf("Suggestion %d is waiting for a person to approve it in the kit. Nothing has changed yet.", id), err
}

type Proposal struct {
	ID         int64  `db:"id"`
	UserID     int64  `db:"user_id"`
	Assistant  string `db:"assistant"`
	Action     string `db:"action"`
	ArgsEnc    []byte `db:"args_enc"`
	SummaryEnc []byte `db:"summary_enc"`
	Status     string `db:"status"`
	CreatedAt  string `db:"created_at"`
	DecidedBy  string `db:"decided_by"`
	DecidedAt  string `db:"decided_at"`
	Summary    string
}

// Proposals lists suggestions from the actor's own assistants, or from all of them for an administrator.
func (a *App) Proposals(ctx context.Context, who Actor, status string) ([]Proposal, error) {
	list, err := all[Proposal](ctx, a.DB, "SELECT * FROM proposals WHERE (? OR user_id=?) AND (?='' OR status=?) ORDER BY status='waiting' DESC, id DESC LIMIT 200", who.Admin() && who.Via != ViaMCP, who.UserID, status, status)
	for i := range list {
		if list[i].Summary, err = a.Keys.Open("proposal", list[i].SummaryEnc); err != nil {
			return nil, err
		}
	}
	return list, err
}

func (a *App) WaitingCount(ctx context.Context, who Actor) (int64, error) {
	return count(ctx, a.DB, "SELECT count(*) AS n FROM proposals WHERE (? OR user_id=?) AND status='waiting'", who.Admin(), who.UserID)
}

// DecideProposal carries out or turns down a suggestion. The change is made as
// the person deciding, so it can never exceed what they could do themselves.
func (a *App) DecideProposal(ctx context.Context, who Actor, id int64, approve bool) error {
	if who.Via == ViaMCP {
		return ErrForbidden
	}
	p, err := one[Proposal](ctx, a.DB, "SELECT * FROM proposals WHERE id=? AND (? OR user_id=?)", id, who.Admin(), who.UserID)
	if err != nil {
		return err
	}
	status := "rejected"
	if approve {
		status = "approved"
	}
	// Claim it first, so that two people pressing at once cannot run it twice.
	err = a.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE proposals SET status=?, decided_by=?, decided_at=? WHERE id=? AND status='waiting'", status, who.Label(), now(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return UserErr("This suggestion has already been decided")
		}
		return a.audit(ctx, tx, who, "suggestion."+status, fmt.Sprintf("suggestion %d", id), p.Action+", from "+p.Assistant)
	})
	if err != nil || !approve {
		return err
	}
	undo := func(cause error) error {
		if _, err := a.DB.ExecContext(ctx, "UPDATE proposals SET status='waiting', decided_by='', decided_at='' WHERE id=?", id); err != nil {
			return err
		}
		if err := a.Log(ctx, who, "suggestion.failed", fmt.Sprintf("suggestion %d", id), "returned to waiting"); err != nil {
			return err
		}
		return cause
	}
	body, err := a.Keys.Open("proposal", p.ArgsEnc)
	if err != nil {
		return undo(err)
	}
	var x ChangeArgs
	if err := json.Unmarshal([]byte(body), &x); err != nil {
		return undo(err)
	}
	x.askedBy = p.UserID
	studyID, pids, err := x.parse(p.Action)
	if err != nil {
		return undo(err)
	}
	if err := changes[p.Action].run(ctx, a, who, x, studyID, pids); err != nil {
		return undo(err)
	}
	return nil
}

// scrubProposals empties suggestions that mention an erased person or purged study.
func (a *App) scrubProposals(ctx context.Context, tx *sql.Tx, ref string) error {
	list, err := all[Proposal](ctx, tx, "SELECT * FROM proposals WHERE args_enc IS NOT NULL")
	if err != nil {
		return err
	}
	prefix, _, _ := strings.Cut(ref, "-")
	want, _ := ParseRef(prefix, ref)
	for _, p := range list {
		body, err := a.Keys.Open("proposal", p.ArgsEnc)
		if err != nil {
			return err
		}
		var x ChangeArgs
		if err := json.Unmarshal([]byte(body), &x); err != nil {
			return err
		}
		refs := append([]string{x.Participant}, x.Participants...)
		if prefix == "S" {
			refs = []string{x.Study}
		}
		for _, r := range refs {
			if id, err := ParseRef(prefix, r); err == nil && id == want {
				if _, err := tx.ExecContext(ctx, "UPDATE proposals SET args_enc=NULL, summary_enc=NULL, status=CASE status WHEN 'waiting' THEN 'rejected' ELSE status END WHERE id=?", p.ID); err != nil {
					return err
				}
				break
			}
		}
	}
	return nil
}
