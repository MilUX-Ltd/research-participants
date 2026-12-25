package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Study struct {
	ID            int64  `db:"id"`
	Title         string `db:"title"`
	Purpose       string `db:"purpose"`
	Method        string `db:"method"`
	Status        string `db:"status"`
	Target        int    `db:"target"`
	Controller    string `db:"controller"`
	LawfulBasis   string `db:"lawful_basis"`
	EthicsStatus  string `db:"ethics_status"`
	EthicsRef     string `db:"ethics_ref"`
	Gatekeeper    string `db:"gatekeeper"`
	AIAllowed     bool   `db:"ai_allowed"`
	ScreenerToken string `db:"screener_token"`
	CreatedAt     string `db:"created_at"`
	ClosedAt      string `db:"closed_at"`
	ReviewAt      string `db:"review_at"`
	PurgedAt      string `db:"purged_at"`
	People        int64  `db:"people"`
	TookPart      int64  `db:"took_part"`
	// AskedBy also joins a new study's team, when their assistant suggested it.
	AskedBy int64
}

func (s Study) Ref() string { return StudyRef(s.ID) }

const studyColumns = `s.*, (SELECT count(*) FROM study_people x WHERE x.study_id=s.id) AS people,
	(SELECT count(*) FROM study_people x WHERE x.study_id=s.id AND x.stage='took_part') AS took_part`

func studyClause(who Actor) (string, []any) {
	if who.Admin() {
		return "1=1", nil
	}
	return "s.id IN (SELECT study_id FROM study_members WHERE user_id=?)", []any{who.UserID}
}

func (a *App) Studies(ctx context.Context, who Actor) ([]Study, error) {
	clause, args := studyClause(who)
	return all[Study](ctx, a.DB, "SELECT "+studyColumns+" FROM studies s WHERE "+clause+" ORDER BY s.status='closed', s.id DESC", args...)
}

// Study loads a study the actor belongs to. Anyone else is told it does not exist.
func (a *App) Study(ctx context.Context, who Actor, id int64) (Study, error) {
	clause, args := studyClause(who)
	return one[Study](ctx, a.DB, "SELECT "+studyColumns+" FROM studies s WHERE s.id=? AND "+clause, append([]any{id}, args...)...)
}

func (a *App) ParticipantStudies(ctx context.Context, who Actor, pid int64) ([]Study, error) {
	clause, args := studyClause(who)
	return all[Study](ctx, a.DB, "SELECT "+studyColumns+" FROM studies s WHERE s.id IN (SELECT study_id FROM study_people WHERE participant_id=?) AND "+clause+" ORDER BY s.id DESC", append([]any{pid}, args...)...)
}

var lawfulBases = []string{"", "consent", "public task", "legitimate interests", "contract", "legal obligation"}

func LawfulBases() []string { return lawfulBases }

func (s *Study) clean() error {
	s.Title, s.Purpose, s.Method = clean(s.Title, 200), clean(s.Purpose, 4000), clean(s.Method, 200)
	s.Controller, s.EthicsRef, s.Gatekeeper = clean(s.Controller, 200), clean(s.EthicsRef, 300), clean(s.Gatekeeper, 300)
	if s.Title == "" {
		return UserErr("Give the study a title")
	}
	if !slices.Contains(lawfulBases, s.LawfulBasis) {
		return UserErr("Choose a lawful basis from the list")
	}
	if !slices.Contains([]string{"not_assessed", "not_required", "in_review", "approved", "refused"}, s.EthicsStatus) {
		return UserErr("Choose an ethics status from the list")
	}
	if s.Target < 0 || s.Target > 100000 {
		return UserErr("The target must be a positive number")
	}
	return nil
}

func (a *App) CreateStudy(ctx context.Context, who Actor, s Study) (int64, error) {
	if who.UserID == 0 {
		return 0, ErrForbidden
	}
	s.EthicsStatus = "not_assessed"
	if err := s.clean(); err != nil {
		return 0, err
	}
	p, err := a.Policy(ctx)
	if err != nil {
		return 0, err
	}
	var id int64
	err = a.tx(ctx, func(tx *sql.Tx) error {
		var err error
		id, err = insert(ctx, tx, "INSERT INTO studies(title,purpose,method,target,controller,lawful_basis,ai_allowed,screener_token,created_at) VALUES(?,?,?,?,?,?,?,?,?)",
			s.Title, s.Purpose, s.Method, s.Target, s.Controller, s.LawfulBasis, p.On("ai_new_studies"), NewToken(), now())
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO study_members VALUES(?,?)", id, who.UserID); err != nil {
			return err
		}
		if s.AskedBy != 0 {
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO study_members VALUES(?,?)", id, s.AskedBy); err != nil {
				return err
			}
		}
		return a.audit(ctx, tx, who, "study.create", StudyRef(id), "")
	})
	return id, err
}

func (a *App) UpdateStudy(ctx context.Context, who Actor, s Study) error {
	old, err := a.Study(ctx, who, s.ID)
	if err != nil {
		return err
	}
	if err := s.clean(); err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE studies SET title=?,purpose=?,method=?,target=?,controller=?,lawful_basis=?,ethics_status=?,ethics_ref=?,gatekeeper=? WHERE id=?",
			s.Title, s.Purpose, s.Method, s.Target, s.Controller, s.LawfulBasis, s.EthicsStatus, s.EthicsRef, s.Gatekeeper, s.ID); err != nil {
			return err
		}
		detail := ""
		if old.EthicsStatus != s.EthicsStatus {
			detail = "ethics: " + old.EthicsStatus + " to " + s.EthicsStatus
		}
		return a.audit(ctx, tx, who, "study.update", s.Ref(), detail)
	})
}

// SetStudyAI opens or closes one study to assistants.
func (a *App) SetStudyAI(ctx context.Context, who Actor, id int64, allowed bool) error {
	if who.Via == ViaMCP {
		return ErrForbidden
	}
	if _, err := a.Study(ctx, who, id); err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE studies SET ai_allowed=? WHERE id=?", allowed, id); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "study.ai", StudyRef(id), map[bool]string{true: "allowed", false: "not allowed"}[allowed])
	})
}

// Gaps lists what is still missing before a study may approach anyone.
func (a *App) Gaps(ctx context.Context, s Study) ([]string, error) {
	p, err := a.Policy(ctx)
	if err != nil {
		return nil, err
	}
	var gaps []string
	if s.Purpose == "" {
		gaps = append(gaps, "Say what the study is for")
	}
	if s.LawfulBasis == "" {
		gaps = append(gaps, "Choose the lawful basis for using personal data")
	}
	if s.EthicsStatus == "refused" {
		gaps = append(gaps, "The ethics decision was a refusal")
	} else if p.On("require_ethics") && (s.EthicsStatus != "not_required" && s.EthicsStatus != "approved" || s.EthicsRef == "") {
		gaps = append(gaps, "Record the ethics decision, with its reference or reason")
	}
	if p.On("require_gatekeeper") && s.Gatekeeper == "" {
		gaps = append(gaps, "Record who gave gatekeeper approval to approach people")
	}
	n, err := count(ctx, a.DB, "SELECT count(*) AS n FROM consent_forms WHERE study_id=?", s.ID)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		gaps = append(gaps, "Publish a consent form")
	}
	return gaps, nil
}

func (a *App) SetStudyStatus(ctx context.Context, who Actor, id int64, status string) error {
	s, err := a.Study(ctx, who, id)
	if err != nil {
		return err
	}
	if !slices.Contains([]string{"draft", "recruiting", "fieldwork", "analysis", "closed"}, status) {
		return UserErr("Choose a status")
	}
	if s.PurgedAt != "" {
		return UserErr("This study's personal data has been deleted, so it cannot be reopened")
	}
	if status == "recruiting" || status == "fieldwork" {
		gaps, err := a.Gaps(ctx, s)
		if err != nil {
			return err
		}
		if len(gaps) > 0 {
			return UserErr("Not ready yet. " + strings.Join(gaps, ". ") + ".")
		}
	}
	p, err := a.Policy(ctx)
	if err != nil {
		return err
	}
	closed, review := "", ""
	if status == "closed" {
		closed, review = now(), monthsFrom(time.Now(), p.Int("retention_months"))
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE studies SET status=?, closed_at=?, review_at=? WHERE id=?", status, closed, review, id); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "study.status", s.Ref(), s.Status+" to "+status)
	})
}

func (a *App) Team(ctx context.Context, who Actor, studyID int64) (members, others []User, err error) {
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return nil, nil, err
	}
	const q = "SELECT * FROM users WHERE disabled=0 AND id %s (SELECT user_id FROM study_members WHERE study_id=?) ORDER BY name"
	if members, err = all[User](ctx, a.DB, fmt.Sprintf(q, "IN"), studyID); err != nil {
		return nil, nil, err
	}
	others, err = all[User](ctx, a.DB, fmt.Sprintf(q, "NOT IN"), studyID)
	return members, others, err
}

// SetTeam adds or removes a colleague. Only administrators widen access to a study.
func (a *App) SetTeam(ctx context.Context, who Actor, studyID, userID int64, in bool) error {
	if !who.Admin() {
		return ErrForbidden
	}
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return err
	}
	if _, err := a.User(ctx, userID); err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		q, action := "DELETE FROM study_members WHERE study_id=? AND user_id=?", "study.team_remove"
		if in {
			q, action = "INSERT OR IGNORE INTO study_members VALUES(?,?)", "study.team_add"
		}
		if _, err := tx.ExecContext(ctx, q, studyID, userID); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, action, StudyRef(studyID), fmt.Sprintf("user %d", userID))
	})
}

type Question struct {
	ID        int64         `db:"id"`
	StudyID   int64         `db:"study_id"`
	Label     string        `db:"label"`
	Kind      string        `db:"kind"`
	Options   string        `db:"options"`
	Accept    string        `db:"accept"`
	Required  bool          `db:"required"`
	Sensitive bool          `db:"sensitive"`
	SurveyID  sql.NullInt64 `db:"survey_id"` // empty for the screener
}

func lines(s string) []string {
	var out []string
	for l := range strings.SplitSeq(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

func (q Question) kindOf() string {
	if q.SurveyID.Valid {
		return "survey"
	}
	return "screener"
}

func (q Question) OptionList() []string { return lines(q.Options) }
func (q Question) AcceptList() []string { return lines(q.Accept) }

// numberRange reads "18-65", "18-" or "-65".
func numberRange(s string) (lo, hi float64, ok bool) {
	lo, hi = -1e18, 1e18
	a, b, found := strings.Cut(strings.ReplaceAll(s, " ", ""), "-")
	if !found || a == "" && b == "" {
		return 0, 0, false
	}
	var err1, err2 error
	if a != "" {
		lo, err1 = strconv.ParseFloat(a, 64)
	}
	if b != "" {
		hi, err2 = strconv.ParseFloat(b, 64)
	}
	return lo, hi, err1 == nil && err2 == nil && lo <= hi
}

// Questions are the study's screener.
func (a *App) Questions(ctx context.Context, studyID int64) ([]Question, error) {
	return all[Question](ctx, a.DB, "SELECT * FROM questions WHERE study_id=? AND survey_id IS NULL ORDER BY id", studyID)
}

func (a *App) AddQuestion(ctx context.Context, who Actor, q Question) error {
	s, err := a.Study(ctx, who, q.StudyID)
	if err != nil {
		return err
	}
	if q.SurveyID.Valid {
		v, err := a.survey(ctx, q.StudyID, q.SurveyID.Int64)
		if err != nil {
			return err
		}
		if v.Status != "draft" {
			return errSurveyStarted
		}
		q.Accept = "" // nobody passes or fails a survey
	}
	p, err := a.Policy(ctx)
	if err != nil {
		return err
	}
	q.Label = clean(q.Label, 500)
	q.Options = strings.Join(lines(clean(q.Options, 4000)), "\n")
	q.Accept = strings.Join(lines(clean(q.Accept, 4000)), "\n")
	if q.Label == "" {
		return UserErr("Write the question")
	}
	if q.Sensitive && !p.On("sensitive_questions") {
		return UserErr("Sensitive questions are switched off in Data and AI controls")
	}
	switch q.Kind {
	case "text":
		q.Options, q.Accept = "", ""
	case "number":
		q.Options = ""
		if q.Accept != "" {
			if _, _, ok := numberRange(q.Accept); !ok {
				return UserErr("Write the range that qualifies as 18-65, 18- or -65")
			}
		}
	case "single", "multiple":
		if len(q.OptionList()) < 2 {
			return UserErr("Give at least two choices, one on each line")
		}
		for _, x := range q.AcceptList() {
			if !slices.Contains(q.OptionList(), x) {
				return UserErr(fmt.Sprintf("%q qualifies but is not one of the choices", x))
			}
		}
	default:
		return UserErr("Choose a kind of question")
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		id, err := insert(ctx, tx, "INSERT INTO questions(study_id,label,kind,options,accept,required,sensitive,survey_id) VALUES(?,?,?,?,?,?,?,?)", q.StudyID, q.Label, q.Kind, q.Options, q.Accept, q.Required, q.Sensitive, q.SurveyID)
		if err != nil {
			return err
		}
		return a.audit(ctx, tx, who, q.kindOf()+".add_question", s.Ref(), fmt.Sprintf("question %d", id))
	})
}

func (a *App) DeleteQuestion(ctx context.Context, who Actor, studyID, id int64) error {
	s, err := a.Study(ctx, who, studyID)
	if err != nil {
		return err
	}
	q, err := one[Question](ctx, a.DB, "SELECT * FROM questions WHERE id=? AND study_id=?", id, studyID)
	if err != nil {
		return err
	}
	if q.SurveyID.Valid {
		v, err := a.survey(ctx, studyID, q.SurveyID.Int64)
		if err != nil {
			return err
		}
		if v.Status != "draft" {
			return errSurveyStarted
		}
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM questions WHERE id=? AND study_id=?", id, studyID); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, q.kindOf()+".delete_question", s.Ref(), fmt.Sprintf("question %d", id))
	})
}

// Answer keeps the question's wording, so later edits do not change what was asked.
type Answer struct {
	Question  string   `json:"question"`
	Values    []string `json:"values"`
	Sensitive bool     `json:"sensitive,omitempty"`
}

// judge checks answers against the questions and says whether they qualify.
func judge(qs []Question, given map[int64][]string) ([]Answer, string, error) {
	outcome := "qualifies"
	var out []Answer
	for _, q := range qs {
		var vals []string
		for _, v := range given[q.ID] {
			if v = clean(v, 2000); v != "" {
				vals = append(vals, v)
			}
		}
		if len(vals) == 0 && q.Required {
			return nil, "", UserErr("Answer the question: " + q.Label)
		}
		if q.Kind != "multiple" && len(vals) > 1 {
			return nil, "", UserErr("Give one answer to: " + q.Label)
		}
		pass := q.Accept == ""
		for _, v := range vals {
			switch q.Kind {
			case "number":
				n, err := strconv.ParseFloat(v, 64)
				if err != nil {
					return nil, "", UserErr("Enter a number for: " + q.Label)
				}
				if lo, hi, ok := numberRange(q.Accept); ok && n >= lo && n <= hi {
					pass = true
				}
			case "single", "multiple":
				if !slices.Contains(q.OptionList(), v) {
					return nil, "", UserErr("Choose from the list for: " + q.Label)
				}
				pass = pass || slices.Contains(q.AcceptList(), v)
			}
		}
		if !pass {
			outcome = "does_not_qualify"
		}
		out = append(out, Answer{q.Label, vals, q.Sensitive})
	}
	return out, outcome, nil
}

// Person is a participant within one study.
type Person struct {
	Participant
	StudyID    int64          `db:"study_id"`
	Stage      string         `db:"stage"`
	Outcome    string         `db:"outcome"`
	AnswersEnc []byte         `db:"answers_enc"`
	TokenHash  sql.NullString `db:"token_hash"`
	TokenEnc   []byte         `db:"token_enc"`
	AddedAt    string         `db:"added_at"`
	Lang       string         `db:"lang"`       // the language they last used here
	Consent    string         `db:"consent"`    // status of the latest consent, or ""
	ConsentAI  string         `db:"consent_ai"` // that consent's AI answer
	ConsentAt  string         `db:"consent_at"` // when it was given
	Answers    []Answer
}

// AIVisible applies the consent rule: the study's own answer wins, then the
// general one. Any later refusal, here or in another study, beats an earlier yes.
func (p Person) AIVisible(policy Policy) bool {
	if p.Status == "erased" || p.Stage == "withdrawn" || p.Consent == "withdrawn" {
		return false
	}
	if !policy.On("ai_require_consent") {
		return true
	}
	if p.Consent == "given" && p.ConsentAI != "unasked" {
		return p.ConsentAI == "yes" && p.ConsentAt > p.AINoAt
	}
	return p.AIOk == "yes"
}

const personQuery = `SELECT p.*, 0 AS studies, sp.study_id, sp.stage, sp.outcome, sp.answers_enc, sp.token_hash, sp.token_enc, sp.added_at, sp.lang,
	COALESCE((SELECT c.status FROM consents c WHERE c.study_id=sp.study_id AND c.participant_id=sp.participant_id ORDER BY c.id DESC LIMIT 1),'') AS consent,
	COALESCE((SELECT c.ai FROM consents c WHERE c.study_id=sp.study_id AND c.participant_id=sp.participant_id ORDER BY c.id DESC LIMIT 1),'unasked') AS consent_ai,
	COALESCE((SELECT c.decided_at FROM consents c WHERE c.study_id=sp.study_id AND c.participant_id=sp.participant_id ORDER BY c.id DESC LIMIT 1),'') AS consent_at
	FROM study_people sp JOIN participants p ON p.id=sp.participant_id WHERE `

func personContext(kind string, studyID, pid int64) string {
	return fmt.Sprintf("%s:%d:%d", kind, studyID, pid)
}

func (a *App) openPerson(p *Person, contact bool) error {
	if contact {
		if err := a.openIdentity(&p.Participant); err != nil {
			return err
		}
	}
	s, err := a.Keys.Open(personContext("answers", p.StudyID, p.ID), p.AnswersEnc)
	if err != nil || s == "" {
		return err
	}
	return json.Unmarshal([]byte(s), &p.Answers)
}

func (a *App) People(ctx context.Context, who Actor, studyID int64) ([]Person, error) {
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return nil, err
	}
	policy, err := a.Policy(ctx)
	if err != nil {
		return nil, err
	}
	list, err := all[Person](ctx, a.DB, personQuery+"sp.study_id=? ORDER BY p.id", studyID)
	for i := range list {
		if err := a.openPerson(&list[i], a.seesContact(who, policy)); err != nil {
			return nil, err
		}
	}
	return list, err
}

func (a *App) Person(ctx context.Context, who Actor, studyID, pid int64) (Person, error) {
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return Person{}, err
	}
	policy, err := a.Policy(ctx)
	if err != nil {
		return Person{}, err
	}
	p, err := one[Person](ctx, a.DB, personQuery+"sp.study_id=? AND p.id=?", studyID, pid)
	if err != nil {
		return p, err
	}
	return p, a.openPerson(&p, a.seesContact(who, policy))
}

// AddPerson puts an existing participant into a study. Only an administrator, in
// person, can use anyway to add someone who is still resting after another study.
func (a *App) AddPerson(ctx context.Context, who Actor, studyID int64, ref string, anyway bool) error {
	s, err := a.Study(ctx, who, studyID)
	if err != nil {
		return err
	}
	id, err := ParseRef("P", ref)
	if err != nil {
		return err
	}
	// Visibility is checked here, so a researcher cannot reach someone by guessing numbers.
	p, err := a.Participant(ctx, who, id)
	if errors.Is(err, ErrNotFound) {
		return UserErr("There is no participant " + ParticipantRef(id) + " that you can add")
	}
	if err != nil {
		return err
	}
	if p.Status != "active" {
		return UserErr(p.Ref() + " is not available: " + Words(p.Status))
	}
	if s.Status == "closed" {
		return UserErr("This study is closed")
	}
	policy, err := a.Policy(ctx)
	if err != nil {
		return err
	}
	rest, err := a.restedOn(ctx, policy, studyID, id)
	if err != nil {
		return err
	}
	if rest != "" && !(anyway && who.Admin() && who.Via == ViaWeb) {
		return UserErr(p.Ref() + " took part in a study recently and is resting until " + rest + ". An administrator can add them sooner.")
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		ok, err := a.joinStudy(ctx, tx, who, s, id)
		if err == nil && !ok {
			err = UserErr(p.Ref() + " is already in this study")
		}
		if err == nil && rest != "" {
			err = a.audit(ctx, tx, who, "study.rest_override", p.Ref(), s.Ref())
		}
		return err
	})
}

var Stages = []string{"added", "applied", "shortlisted", "invited", "booked", "took_part", "not_selected", "declined"}

func (a *App) SetStage(ctx context.Context, who Actor, studyID, pid int64, stage string) error {
	p, err := a.Person(ctx, who, studyID, pid)
	if err != nil {
		return err
	}
	if !slices.Contains(Stages, stage) {
		return UserErr("Choose a stage")
	}
	if p.Stage == "withdrawn" {
		return UserErr(p.Ref() + " has withdrawn from this study")
	}
	return a.tx(ctx, func(tx *sql.Tx) error { return a.setStage(ctx, tx, who, studyID, pid, stage) })
}

func (a *App) setStage(ctx context.Context, tx *sql.Tx, who Actor, studyID, pid int64, stage string) error {
	if _, err := tx.ExecContext(ctx, "UPDATE study_people SET stage=? WHERE study_id=? AND participant_id=?", stage, studyID, pid); err != nil {
		return err
	}
	return a.audit(ctx, tx, who, "study.stage", ParticipantRef(pid), StudyRef(studyID)+": "+stage)
}

type Application struct {
	Name, Email, Phone, AI string
	Lang                   string // the language they read it in
	Answers                map[int64][]string
}

// Screen records a completed screener, from the public form or filled in by a
// researcher. It never says whether the email address was already known.
func (a *App) Screen(ctx context.Context, who Actor, s Study, in Application) error {
	if s.Status != "recruiting" {
		return UserErr("This study is not taking applications")
	}
	qs, err := a.Questions(ctx, s.ID)
	if err != nil {
		return err
	}
	answers, outcome, err := judge(qs, in.Answers)
	if err != nil {
		return err
	}
	if strings.TrimSpace(in.Email) == "" {
		return UserErr("Enter an email address")
	}
	policy, err := a.Policy(ctx)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(answers)
	return a.tx(ctx, func(tx *sql.Tx) error {
		id, created, err := a.addParticipant(ctx, tx, who, ParticipantInput{Identity: Identity{Name: in.Name, Email: in.Email, Phone: in.Phone}, AIOk: in.AI, Source: "screener " + s.Ref()})
		if err != nil {
			return err
		}
		if !created {
			// Otherwise a researcher could open a hidden record by knowing its email address.
			if who.Via == ViaWeb {
				clause, args := a.visibleClause(who, policy)
				n, err := count(ctx, tx, "SELECT count(*) AS n FROM participants p WHERE p.id=? AND "+clause, append([]any{id}, args...)...)
				if err != nil {
					return err
				}
				if n == 0 {
					return UserErr("Someone with that email address is already held here. Ask an administrator to add them to this study.")
				}
			}
			if err := a.refuseAI(ctx, tx, who, id, in.AI); err != nil {
				return err
			}
		}
		// The first set of answers stands, so nobody can retry a screener until it passes.
		res, err := tx.ExecContext(ctx, `INSERT INTO study_people(study_id,participant_id,stage,outcome,answers_enc,added_at) VALUES(?,?,'applied',?,?,?)
			ON CONFLICT DO UPDATE SET outcome=excluded.outcome, answers_enc=excluded.answers_enc WHERE answers_enc IS NULL AND stage='added'`,
			s.ID, id, outcome, a.Keys.Seal(personContext("answers", s.ID, id), string(body)), now())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		if err := setLang(ctx, tx, s.ID, id, a.Langs.Get(in.Lang).Code); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "screener.answer", ParticipantRef(id), s.Ref()+": "+outcome)
	})
}

// refuseAI applies a "no" given for a known record. A "yes" typed into a public
// form is not trusted for one, because the form cannot prove who filled it in.
func (a *App) refuseAI(ctx context.Context, tx *sql.Tx, who Actor, id int64, ai string) error {
	if ai != "no" {
		return nil
	}
	if _, err := tx.ExecContext(ctx, "UPDATE participants SET ai_ok='no', ai_no_at=? WHERE id=?", now(), id); err != nil {
		return err
	}
	return a.audit(ctx, tx, who, "participant.ai", ParticipantRef(id), "no")
}

func (a *App) publicOn(ctx context.Context) error {
	p, err := a.Policy(ctx)
	if err != nil {
		return err
	}
	if !p.On("public_forms") {
		return ErrNotFound
	}
	return nil
}

func (a *App) PublicScreener(ctx context.Context, token string) (Study, error) {
	if err := a.publicOn(ctx); err != nil {
		return Study{}, err
	}
	return one[Study](ctx, a.DB, "SELECT "+studyColumns+" FROM studies s WHERE s.screener_token=? AND s.status='recruiting'", token)
}

func (a *App) PublicPanel(ctx context.Context, token string) (Panel, error) {
	if err := a.publicOn(ctx); err != nil {
		return Panel{}, err
	}
	return one[Panel](ctx, a.DB, "SELECT "+panelColumns+" FROM panels x WHERE x.token=? AND x.open=1", token)
}

func (a *App) JoinPanel(ctx context.Context, x Panel, in ParticipantInput) error {
	who := Actor{Name: "visitor", Via: ViaPublic}
	if strings.TrimSpace(in.Email) == "" {
		return UserErr("Enter an email address")
	}
	in.Source = fmt.Sprintf("panel %d", x.ID)
	return a.tx(ctx, func(tx *sql.Tx) error {
		id, created, err := a.addParticipant(ctx, tx, who, in)
		if err != nil {
			return err
		}
		if !created {
			if err := a.refuseAI(ctx, tx, who, id, in.AIOk); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO panel_members VALUES(?,?,?)", x.ID, id, now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "panel.join", ParticipantRef(id), fmt.Sprintf("panel %d", x.ID))
	})
}

// Link returns the address of a participant's own page for one study, making it on first use.
func (a *App) Link(ctx context.Context, who Actor, studyID, pid int64) (string, error) {
	if who.Via == ViaMCP {
		return "", ErrForbidden
	}
	policy, err := a.Policy(ctx)
	if err != nil {
		return "", err
	}
	if !policy.On("public_forms") {
		return "", UserErr("Public web forms are switched off, so participants have no page of their own. Record consent with them instead.")
	}
	p, err := a.Person(ctx, who, studyID, pid)
	if err != nil {
		return "", err
	}
	if p.Status == "erased" {
		return "", UserErr("This record has been erased")
	}
	context := personContext("link", studyID, pid)
	token, err := a.Keys.Open(context, p.TokenEnc)
	if err != nil {
		return "", err
	}
	if token == "" {
		token = NewToken()
		err = a.tx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, "UPDATE study_people SET token_hash=?, token_enc=? WHERE study_id=? AND participant_id=?", HashToken(token), a.Keys.Seal(context, token), studyID, pid); err != nil {
				return err
			}
			return a.audit(ctx, tx, who, "study.link", p.Ref(), StudyRef(studyID))
		})
	}
	return a.URL + "/p/" + token, err
}

// ByLink finds the participant and study behind a personal link.
func (a *App) ByLink(ctx context.Context, token string) (Study, Person, error) {
	if err := a.publicOn(ctx); err != nil {
		return Study{}, Person{}, err
	}
	p, err := one[Person](ctx, a.DB, personQuery+"sp.token_hash=? AND p.status<>'erased'", HashToken(token))
	if err != nil {
		return Study{}, p, err
	}
	if err := a.openPerson(&p, true); err != nil {
		return Study{}, p, err
	}
	s, err := one[Study](ctx, a.DB, "SELECT "+studyColumns+" FROM studies s WHERE s.id=? AND s.purged_at=''", p.StudyID)
	return s, p, err
}

// Words turns a stored value such as "took_part" into "took part".
func Words(s string) string { return strings.ReplaceAll(s, "_", " ") }
