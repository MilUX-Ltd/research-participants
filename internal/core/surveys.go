package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Survey is a set of questions for people who have agreed to take part.
type Survey struct {
	ID        int64  `db:"id"`
	StudyID   int64  `db:"study_id"`
	Title     string `db:"title"`
	Intro     string `db:"intro"`
	Repeats   bool   `db:"repeats"` // can be answered more than once, as a diary is
	Status    string `db:"status"`
	CreatedAt string `db:"created_at"`
	Answers   int64  `db:"answers"`
	Mine      int64  // how often the participant looking at it has answered
}

const surveyColumns = "v.*, (SELECT count(*) FROM survey_answers r WHERE r.survey_id=v.id) AS answers"

func (a *App) Surveys(ctx context.Context, who Actor, studyID int64) ([]Survey, error) {
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return nil, err
	}
	return all[Survey](ctx, a.DB, "SELECT "+surveyColumns+" FROM surveys v WHERE v.study_id=? ORDER BY v.id", studyID)
}

func (a *App) Survey(ctx context.Context, who Actor, studyID, id int64) (Survey, error) {
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return Survey{}, err
	}
	return a.survey(ctx, studyID, id)
}

func (a *App) survey(ctx context.Context, studyID, id int64) (Survey, error) {
	return one[Survey](ctx, a.DB, "SELECT "+surveyColumns+" FROM surveys v WHERE v.id=? AND v.study_id=?", id, studyID)
}

func (a *App) SurveyQuestions(ctx context.Context, id int64) ([]Question, error) {
	return all[Question](ctx, a.DB, "SELECT * FROM questions WHERE survey_id=? ORDER BY id", id)
}

var errSurveyStarted = UserErr("This survey has been opened, so its questions cannot change. Move it back to draft first, which is possible until someone answers.")

// SaveSurvey makes a survey, or changes one that is still a draft.
func (a *App) SaveSurvey(ctx context.Context, who Actor, v Survey) (int64, error) {
	if who.Via == ViaMCP {
		return 0, ErrForbidden
	}
	s, err := a.Study(ctx, who, v.StudyID)
	if err != nil {
		return 0, err
	}
	if s.PurgedAt != "" {
		return 0, UserErr("This study's personal data has been deleted, so it cannot be reopened")
	}
	if v.Title, v.Intro = clean(v.Title, 200), clean(v.Intro, 4000); v.Title == "" {
		return 0, UserErr("Give the survey a title")
	}
	return v.ID, a.tx(ctx, func(tx *sql.Tx) error {
		if v.ID == 0 {
			if v.ID, err = insert(ctx, tx, "INSERT INTO surveys(study_id,title,intro,repeats,created_at) VALUES(?,?,?,?,?)", v.StudyID, v.Title, v.Intro, v.Repeats, now()); err != nil {
				return err
			}
			return a.audit(ctx, tx, who, "survey.create", s.Ref(), fmt.Sprintf("survey %d", v.ID))
		}
		res, err := tx.ExecContext(ctx, "UPDATE surveys SET title=?, intro=?, repeats=? WHERE id=? AND study_id=? AND status='draft'", v.Title, v.Intro, v.Repeats, v.ID, v.StudyID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return errSurveyStarted
		}
		return a.audit(ctx, tx, who, "survey.update", s.Ref(), fmt.Sprintf("survey %d", v.ID))
	})
}

func (a *App) SetSurveyStatus(ctx context.Context, who Actor, studyID, id int64, status string) error {
	if who.Via == ViaMCP {
		return ErrForbidden
	}
	v, err := a.Survey(ctx, who, studyID, id)
	if err != nil {
		return err
	}
	switch status {
	case "open":
		qs, err := a.SurveyQuestions(ctx, id)
		if err != nil {
			return err
		}
		if len(qs) == 0 {
			return UserErr("Add a question before opening the survey")
		}
	case "draft":
		if v.Answers > 0 {
			return UserErr("People have answered this survey, so it cannot go back to draft")
		}
	case "closed":
	default:
		return UserErr("Choose a status")
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		// Checked again here, in case someone answered in the meantime.
		res, err := tx.ExecContext(ctx, "UPDATE surveys SET status=? WHERE id=? AND (?<>'draft' OR NOT EXISTS (SELECT 1 FROM survey_answers WHERE survey_id=surveys.id))", status, id, status)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return UserErr("People have answered this survey, so it cannot go back to draft")
		}
		return a.audit(ctx, tx, who, "survey.status", StudyRef(studyID), fmt.Sprintf("survey %d: %s to %s", id, v.Status, status))
	})
}

// mayAnswer says whether someone's part in the study lets them answer surveys.
func mayAnswer(s Study, p Person) bool {
	return p.Consent == "given" && p.Stage != "withdrawn" && p.Status != "erased" && (s.Status == "recruiting" || s.Status == "fieldwork")
}

// OpenSurveys are the ones a participant can see on their own page.
func (a *App) OpenSurveys(ctx context.Context, s Study, p Person) ([]Survey, error) {
	if !mayAnswer(s, p) {
		return nil, nil
	}
	list, err := all[Survey](ctx, a.DB, "SELECT "+surveyColumns+" FROM surveys v WHERE v.study_id=? AND v.status='open' ORDER BY v.id", s.ID)
	for i := range list {
		if list[i].Mine, err = count(ctx, a.DB, "SELECT count(*) AS n FROM survey_answers WHERE survey_id=? AND participant_id=?", list[i].ID, p.ID); err != nil {
			return nil, err
		}
	}
	return list, err
}

// OpenSurvey finds one survey that a participant can answer now.
func (a *App) OpenSurvey(ctx context.Context, s Study, p Person, id int64) (Survey, error) {
	list, err := a.OpenSurveys(ctx, s, p)
	if err != nil {
		return Survey{}, err
	}
	for _, v := range list {
		if v.ID == id && (v.Repeats || v.Mine == 0) {
			return v, nil
		}
	}
	return Survey{}, ErrNotFound
}

func surveyContext(id, studyID, pid int64) string {
	return personContext(fmt.Sprintf("survey %d", id), studyID, pid)
}

// AnswerSurvey keeps one set of answers, from the participant or typed in with them.
func (a *App) AnswerSurvey(ctx context.Context, who Actor, s Study, p Person, id int64, given map[int64][]string) error {
	if who.Via == ViaMCP {
		return ErrForbidden
	}
	if p.StudyID != s.ID {
		return ErrNotFound
	}
	if !mayAnswer(s, p) {
		return UserErr("Only someone who has agreed to take part can answer, while the study is running")
	}
	v, err := a.survey(ctx, s.ID, id)
	if err != nil {
		return err
	}
	if v.Status != "open" {
		return UserErr("This survey is not open")
	}
	qs, err := a.SurveyQuestions(ctx, id)
	if err != nil {
		return err
	}
	answers, _, err := judge(qs, given)
	if err != nil {
		return err
	}
	any := false
	for _, x := range answers {
		any = any || len(x.Values) > 0
	}
	if !any {
		return UserErr("Answer at least one question")
	}
	body, _ := json.Marshal(answers)
	limit := 1
	if v.Repeats {
		limit = 1000
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		n, err := count(ctx, tx, "SELECT count(*) AS n FROM survey_answers WHERE survey_id=? AND participant_id=?", id, p.ID)
		if err != nil {
			return err
		}
		if n >= int64(limit) {
			return UserErr("This survey has already been answered")
		}
		if _, err := insert(ctx, tx, "INSERT INTO survey_answers(survey_id,study_id,participant_id,answers_enc,recorded_by,answered_at) VALUES(?,?,?,?,?,?)",
			id, s.ID, p.ID, a.Keys.Seal(surveyContext(id, s.ID, p.ID), string(body)), who.Label(), now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "survey.answer", p.Ref(), fmt.Sprintf("%s survey %d", s.Ref(), id))
	})
}

type SurveyAnswer struct {
	ID          int64    `db:"id" json:"-"`
	SurveyID    int64    `db:"survey_id" json:"-"`
	StudyID     int64    `db:"study_id" json:"-"`
	Participant int64    `db:"participant_id" json:"-"`
	AnswersEnc  []byte   `db:"answers_enc" json:"-"`
	RecordedBy  string   `db:"recorded_by" json:"recorded_by"`
	AnsweredAt  string   `db:"answered_at" json:"answered_at"`
	Survey      string   `db:"title" json:"survey"`
	Answers     []Answer `json:"answers"`
}

func (r SurveyAnswer) Ref() string { return ParticipantRef(r.Participant) }

func (a *App) surveyAnswers(ctx context.Context, where string, args ...any) ([]SurveyAnswer, error) {
	list, err := all[SurveyAnswer](ctx, a.DB, "SELECT r.*, v.title FROM survey_answers r JOIN surveys v ON v.id=r.survey_id WHERE "+where+" ORDER BY r.id", args...)
	if err != nil {
		return nil, err
	}
	for i := range list {
		r := &list[i]
		body, err := a.Keys.Open(surveyContext(r.SurveyID, r.StudyID, r.Participant), r.AnswersEnc)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(body), &r.Answers); err != nil {
			return nil, err
		}
	}
	return list, nil
}

func (a *App) SurveyAnswers(ctx context.Context, who Actor, studyID, id int64) ([]SurveyAnswer, error) {
	if _, err := a.Survey(ctx, who, studyID, id); err != nil {
		return nil, err
	}
	return a.surveyAnswers(ctx, "r.survey_id=?", id)
}

// Tally is one question's answers added up.
type Tally struct {
	Question string
	Kind     string
	Answered int
	Rows     []TallyRow
	Low      float64
	High     float64
	Mean     float64
}

type TallyRow struct {
	Choice  string
	N       int
	Percent int // of the people who answered
}

// Tallies relies on a survey's questions staying the same once it has answers.
func Tallies(qs []Question, list []SurveyAnswer) []Tally {
	var out []Tally
	for i, q := range qs {
		t := Tally{Question: q.Label, Kind: q.Kind}
		counts, sum := map[string]int{}, 0.0
		for _, r := range list {
			if i >= len(r.Answers) || len(r.Answers[i].Values) == 0 {
				continue
			}
			t.Answered++
			for _, v := range r.Answers[i].Values {
				counts[v]++
			}
			if n, err := strconv.ParseFloat(r.Answers[i].Values[0], 64); q.Kind == "number" && err == nil {
				if t.Answered == 1 {
					t.Low, t.High = n, n
				}
				t.Low, t.High, sum = min(t.Low, n), max(t.High, n), sum+n
			}
		}
		if t.Answered > 0 {
			t.Mean = sum / float64(t.Answered)
		}
		for _, o := range q.OptionList() {
			row := TallyRow{Choice: o, N: counts[o]}
			if t.Answered > 0 {
				row.Percent = (row.N*200 + t.Answered) / (2 * t.Answered)
			}
			t.Rows = append(t.Rows, row)
		}
		out = append(out, t)
	}
	return out
}

// surveyTable is one row for each set of answers, against participant numbers.
func surveyTable(qs []Question, list []SurveyAnswer, sensitive bool) string {
	head := []string{"participant", "answered_at"}
	for _, q := range qs {
		if sensitive || !q.Sensitive {
			head = append(head, safeCell(q.Label))
		}
	}
	rows := [][]string{head}
	for _, r := range list {
		row := []string{r.Ref(), r.AnsweredAt}
		for _, x := range r.Answers {
			if sensitive || !x.Sensitive {
				row = append(row, safeCell(strings.Join(x.Values, "; ")))
			}
		}
		rows = append(rows, row)
	}
	return toCSV(rows)
}

func (a *App) SurveyCSV(ctx context.Context, who Actor, studyID, id int64) (string, error) {
	if who.Via == ViaMCP {
		return "", ErrForbidden
	}
	list, err := a.SurveyAnswers(ctx, who, studyID, id)
	if err != nil {
		return "", err
	}
	qs, err := a.SurveyQuestions(ctx, id)
	if err != nil {
		return "", err
	}
	return surveyTable(qs, list, true), a.Log(ctx, who, "survey.export", StudyRef(studyID), fmt.Sprintf("survey %d, %d answers", id, len(list)))
}

type AISurveyAnswer struct {
	Participant string   `json:"participant"`
	Answered    string   `json:"answered"`
	Answers     []Answer `json:"answers"`
}

type AISurvey struct {
	Survey    string           `json:"survey"`
	Status    string           `json:"status"`
	Questions []string         `json:"questions"`
	Answers   []AISurveyAnswer `json:"answers"`
}

// AISurveys gives an assistant a study's survey answers, without the sensitive
// ones or those of anyone who has not agreed to AI processing.
func (a *App) AISurveys(ctx context.Context, who Actor, ref string) ([]AISurvey, Withheld, error) {
	var w Withheld
	p, err := a.aiPolicy(ctx, "ai_read_surveys")
	if err != nil {
		return nil, w, err
	}
	s, err := a.aiStudy(ctx, who, ref)
	if err != nil {
		return nil, w, err
	}
	seen, _, w, err := a.aiPeople(ctx, who, p, s.ID)
	if err != nil {
		return nil, w, err
	}
	surveys, err := a.Surveys(ctx, who, s.ID)
	out := []AISurvey{}
	for _, v := range surveys {
		x := AISurvey{Survey: v.Title, Status: v.Status, Answers: []AISurveyAnswer{}}
		qs, err := a.SurveyQuestions(ctx, v.ID)
		if err != nil {
			return nil, w, err
		}
		for _, q := range qs {
			x.Questions = append(x.Questions, q.Label)
		}
		list, err := a.surveyAnswers(ctx, "r.survey_id=?", v.ID)
		if err != nil {
			return nil, w, err
		}
		for _, r := range list {
			if _, ok := seen[r.Participant]; !ok {
				continue
			}
			row := AISurveyAnswer{Participant: r.Ref(), Answered: r.AnsweredAt}
			for _, ans := range r.Answers {
				if !ans.Sensitive {
					row.Answers = append(row.Answers, ans)
				}
			}
			x.Answers = append(x.Answers, row)
		}
		out = append(out, x)
	}
	return out, w, err
}
