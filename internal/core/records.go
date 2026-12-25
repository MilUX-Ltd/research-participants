package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// This file holds the records kept around the research: files held elsewhere,
// contact made elsewhere, data requests and approved wording. Assistants reach
// none of it.

// date reads a day typed into a form, in the kit's time zone.
func (a *App) date(s string) (time.Time, error) {
	t, err := time.ParseInLocation("2006-01-02", strings.TrimSpace(s), a.Zone)
	if err != nil {
		return t, UserErr("Enter the date as 2030-05-01")
	}
	return t, nil
}

func (a *App) today() time.Time {
	n := time.Now().In(a.Zone)
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, a.Zone)
}

// pastDate reads a day that must not be in the future.
func (a *App) pastDate(s string) (time.Time, error) {
	t, err := a.date(s)
	if err == nil && t.After(a.today()) {
		err = UserErr("That date is in the future")
	}
	return t, err
}

var FileKinds = []string{"recording", "transcript", "notes", "photo", "signed_form", "other"}

// FileLink says where something about a participant is kept. The kit never
// holds or opens the file itself.
type FileLink struct {
	ID          int64  `db:"id" json:"-"`
	StudyID     int64  `db:"study_id" json:"-"`
	Participant int64  `db:"participant_id" json:"-"`
	Kind        string `db:"kind" json:"kind"`
	LocationEnc []byte `db:"location_enc" json:"-"`
	DeleteBy    string `db:"delete_by" json:"delete_by"`
	CreatedAt   string `db:"created_at" json:"added"`
	DeletedAt   string `db:"deleted_at" json:"deleted,omitempty"`
	DeletedBy   string `db:"deleted_by" json:"-"`
	Location    string `json:"location,omitempty"`
}

func (f FileLink) Ref() string { return ParticipantRef(f.Participant) }

func (f FileLink) Due() bool { return f.DeletedAt == "" && f.DeleteBy <= now() }

func (a *App) files(ctx context.Context, where string, args ...any) ([]FileLink, error) {
	list, err := all[FileLink](ctx, a.DB, "SELECT * FROM files WHERE "+where+" ORDER BY deleted_at<>'', delete_by, id", args...)
	for i := range list {
		f := &list[i]
		if f.Location, err = a.Keys.Open(personContext("file", f.StudyID, f.Participant), f.LocationEnc); err != nil {
			return nil, err
		}
	}
	return list, err
}

func (a *App) Files(ctx context.Context, who Actor, studyID int64) ([]FileLink, error) {
	if who.Via == ViaMCP {
		return nil, ErrForbidden
	}
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return nil, err
	}
	return a.files(ctx, "study_id=?", studyID)
}

func (a *App) deleteBy(s string) (string, error) {
	t, err := a.date(s)
	if err != nil {
		return "", err
	}
	if !t.After(a.today()) || t.After(a.today().AddDate(10, 0, 0)) {
		return "", UserErr("Choose a date to delete it by, from tomorrow up to ten years ahead")
	}
	return t.UTC().Format(stamp), nil
}

func (a *App) AddFile(ctx context.Context, who Actor, studyID, pid int64, kind, location, deleteBy string) error {
	if who.Via == ViaMCP {
		return ErrForbidden
	}
	p, err := a.Person(ctx, who, studyID, pid)
	if errors.Is(err, ErrNotFound) {
		return UserErr("Choose someone who is in this study")
	}
	if err != nil {
		return err
	}
	if p.Status == "erased" {
		return UserErr("This record has been erased")
	}
	if !slices.Contains(FileKinds, kind) {
		return UserErr("Choose what the file is")
	}
	if location = clean(location, 2000); location == "" {
		return UserErr("Say where the file is kept, so that someone else could find it")
	}
	due, err := a.deleteBy(deleteBy)
	if err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		id, err := insert(ctx, tx, "INSERT INTO files(study_id,participant_id,kind,location_enc,delete_by,created_at) VALUES(?,?,?,?,?,?)",
			studyID, pid, kind, a.Keys.Seal(personContext("file", studyID, pid), location), due, now())
		if err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "file.add", p.Ref(), fmt.Sprintf("%s file %d, %s", StudyRef(studyID), id, Words(kind)))
	})
}

// SettleFile records that a file has been deleted, or sets a new date for it.
func (a *App) SettleFile(ctx context.Context, who Actor, studyID, id int64, deleted bool, deleteBy string) error {
	if who.Via == ViaMCP {
		return ErrForbidden
	}
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return err
	}
	f, err := one[FileLink](ctx, a.DB, "SELECT * FROM files WHERE id=? AND study_id=?", id, studyID)
	if err != nil {
		return err
	}
	if f.DeletedAt != "" {
		return UserErr("This file is already marked as deleted")
	}
	detail := fmt.Sprintf("%s file %d", StudyRef(studyID), id)
	if deleted {
		// The location goes too: it can name the person, and nothing is there any more.
		return a.erasing(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx, "UPDATE files SET deleted_at=?, deleted_by=?, location_enc=NULL WHERE id=?", now(), who.Label(), id); err != nil {
				return err
			}
			return a.audit(ctx, tx, who, "file.deleted", f.Ref(), detail)
		})
	}
	due, err := a.deleteBy(deleteBy)
	if err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE files SET delete_by=? WHERE id=?", due, id); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "file.keep", f.Ref(), detail+" until "+due[:10])
	})
}

// filesDueNow brings forward the date for files that should no longer be kept.
func filesDueNow(ctx context.Context, tx *sql.Tx, where string, args ...any) error {
	_, err := tx.ExecContext(ctx, "UPDATE files SET delete_by=? WHERE deleted_at='' AND delete_by>? AND "+where, append([]any{now(), now()}, args...)...)
	return err
}

// FilesDue lists files past their date, in studies the actor belongs to.
func (a *App) FilesDue(ctx context.Context, who Actor) ([]FileLink, error) {
	if who.Via == ViaMCP {
		return nil, ErrForbidden
	}
	clause, args := studyClause(who)
	return a.files(ctx, "deleted_at='' AND delete_by<=? AND study_id IN (SELECT s.id FROM studies s WHERE "+clause+")", append([]any{now()}, args...)...)
}

var ContactHows = []string{"phone", "email", "in_person", "letter", "other"}

type Contact struct {
	ID          int64  `db:"id" json:"-"`
	Participant int64  `db:"participant_id" json:"-"`
	How         string `db:"how" json:"how"`
	HappenedAt  string `db:"happened_at" json:"when"`
	NoteEnc     []byte `db:"note_enc" json:"-"`
	Author      string `db:"author" json:"recorded_by"`
	CreatedAt   string `db:"created_at" json:"-"`
	Note        string `json:"note"`
}

func contactContext(pid int64) string { return fmt.Sprintf("contact:%d", pid) }

// contactAccess allows people who may see both the participant and who they are.
func (a *App) contactAccess(ctx context.Context, who Actor, pid int64) (Participant, error) {
	policy, err := a.Policy(ctx)
	if err != nil {
		return Participant{}, err
	}
	if who.Via == ViaMCP {
		return Participant{}, ErrForbidden
	}
	p, err := a.Participant(ctx, who, pid)
	if err == nil && !a.seesContact(who, policy) {
		err = ErrForbidden
	}
	return p, err
}

// Contacts lists contact made outside the kit, newest first.
func (a *App) Contacts(ctx context.Context, who Actor, pid int64) ([]Contact, error) {
	if _, err := a.contactAccess(ctx, who, pid); err != nil {
		return nil, err
	}
	list, err := all[Contact](ctx, a.DB, "SELECT * FROM contacts WHERE participant_id=? ORDER BY happened_at DESC, id DESC", pid)
	for i := range list {
		if list[i].Note, err = a.Keys.Open(contactContext(pid), list[i].NoteEnc); err != nil {
			return nil, err
		}
	}
	return list, err
}

func (a *App) AddContact(ctx context.Context, who Actor, pid int64, how, on, note string) error {
	p, err := a.contactAccess(ctx, who, pid)
	if err != nil {
		return err
	}
	if p.Status == "erased" {
		return UserErr("This record has been erased")
	}
	if !slices.Contains(ContactHows, how) {
		return UserErr("Choose how you were in touch")
	}
	if note = clean(note, 4000); note == "" {
		return UserErr("Write a short note")
	}
	t, err := a.pastDate(on)
	if err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := insert(ctx, tx, "INSERT INTO contacts(participant_id,how,happened_at,note_enc,author,created_at) VALUES(?,?,?,?,?,?)",
			pid, how, t.UTC().Format(stamp), a.Keys.Seal(contactContext(pid), note), who.Label(), now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "contact.add", p.Ref(), Words(how))
	})
}

var RequestKinds = []string{"access", "correct", "erase", "restrict", "object", "portability"}

// DataRequest is someone asking to use a right over their own data.
type DataRequest struct {
	ID          int64  `db:"id" json:"-"`
	Participant int64  `db:"participant_id" json:"-"`
	Kind        string `db:"kind" json:"kind"`
	ReceivedAt  string `db:"received_at" json:"received"`
	DueAt       string `db:"due_at" json:"due"`
	Author      string `db:"author" json:"recorded_by"`
	Outcome     string `db:"outcome" json:"outcome"`
	NoteEnc     []byte `db:"note_enc" json:"-"`
	ClosedAt    string `db:"closed_at" json:"closed,omitempty"`
	Note        string `json:"note,omitempty"`
}

func (r DataRequest) Ref() string { return ParticipantRef(r.Participant) }

// Overdue compares with the start of the day after the due date.
func (r DataRequest) Overdue() bool {
	t, _ := time.Parse(stamp, r.DueAt)
	return r.Outcome == "" && !time.Now().Before(t.AddDate(0, 0, 1))
}

// monthOn is the same day next month, or that month's last day if it is shorter.
func monthOn(t time.Time) time.Time {
	due := t.AddDate(0, 1, 0)
	if due.Day() != t.Day() {
		due = due.AddDate(0, 0, -due.Day())
	}
	return due
}

func requestContext(pid int64) string { return fmt.Sprintf("request:%d", pid) }

// AddRequest records a request. Anyone on the team may be the one who is asked.
func (a *App) AddRequest(ctx context.Context, who Actor, pid int64, kind, received string) error {
	if who.UserID == 0 || who.Via == ViaMCP {
		return ErrForbidden
	}
	p, err := a.Participant(ctx, who, pid)
	if err != nil {
		return err
	}
	if !slices.Contains(RequestKinds, kind) {
		return UserErr("Choose what they asked for")
	}
	t, err := a.pastDate(received)
	if err != nil {
		return err
	}
	due := monthOn(t)
	return a.tx(ctx, func(tx *sql.Tx) error {
		id, err := insert(ctx, tx, "INSERT INTO requests(participant_id,kind,received_at,due_at,author) VALUES(?,?,?,?,?)",
			pid, kind, t.UTC().Format(stamp), due.UTC().Format(stamp), who.Label())
		if err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "request.add", p.Ref(), fmt.Sprintf("request %d: %s", id, kind))
	})
}

func (a *App) requests(ctx context.Context, where string, args ...any) ([]DataRequest, error) {
	list, err := all[DataRequest](ctx, a.DB, "SELECT * FROM requests WHERE "+where+" ORDER BY outcome<>'', due_at, id", args...)
	for i := range list {
		if list[i].Note, err = a.Keys.Open(requestContext(list[i].Participant), list[i].NoteEnc); err != nil {
			return nil, err
		}
	}
	return list, err
}

// Requests is the register, open ones first. Pass open to leave out the rest.
func (a *App) Requests(ctx context.Context, who Actor, open bool) ([]DataRequest, error) {
	if !who.Admin() || who.Via == ViaMCP {
		return nil, ErrForbidden
	}
	if open {
		return a.requests(ctx, "outcome=''")
	}
	return a.requests(ctx, "1=1")
}

func (a *App) CloseRequest(ctx context.Context, who Actor, id int64, outcome, note string) error {
	if !who.Admin() || who.Via == ViaMCP {
		return ErrForbidden
	}
	r, err := one[DataRequest](ctx, a.DB, "SELECT * FROM requests WHERE id=?", id)
	if err != nil {
		return err
	}
	if r.Outcome != "" {
		return UserErr("This request is already closed")
	}
	if outcome != "done" && outcome != "refused" {
		return UserErr("Choose what happened")
	}
	if note = clean(note, 2000); outcome == "refused" && note == "" {
		return UserErr("Say why the request was refused. The person is entitled to the reason.")
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE requests SET outcome=?, note_enc=?, closed_at=? WHERE id=?", outcome, a.Keys.Seal(requestContext(r.Participant), note), now(), id); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "request."+outcome, r.Ref(), fmt.Sprintf("request %d: %s", id, r.Kind))
	})
}

// Template is approved wording for a message. It holds placeholders, never a person's details.
type Template struct {
	ID        int64  `db:"id"`
	Name      string `db:"name"`
	Subject   string `db:"subject"`
	Body      string `db:"body"`
	UpdatedAt string `db:"updated_at"`
	Lang      string `db:"lang"`
	Reminder  bool   `db:"reminder"` // used for automatic reminders, one for each language
}

func (a *App) Templates(ctx context.Context) ([]Template, error) {
	return all[Template](ctx, a.DB, "SELECT * FROM templates ORDER BY name, id")
}

func (a *App) Template(ctx context.Context, id int64) (Template, error) {
	return one[Template](ctx, a.DB, "SELECT * FROM templates WHERE id=?", id)
}

func (a *App) SaveTemplate(ctx context.Context, who Actor, t Template) (int64, error) {
	if !who.Admin() || who.Via == ViaMCP {
		return 0, ErrForbidden
	}
	var err error
	if t.Name = clean(t.Name, 120); t.Name == "" {
		return 0, UserErr("Give the wording a name")
	}
	if t.Subject, t.Body, err = wording(t.Subject, t.Body, Placeholders); err != nil {
		return 0, err
	}
	t.Lang = a.Langs.Get(t.Lang).Code
	err = a.tx(ctx, func(tx *sql.Tx) error {
		if t.Reminder {
			if _, err := tx.ExecContext(ctx, "UPDATE templates SET reminder=0 WHERE lang=?", t.Lang); err != nil {
				return err
			}
		}
		if t.ID == 0 {
			if t.ID, err = insert(ctx, tx, "INSERT INTO templates(name,subject,body,updated_at,lang,reminder) VALUES(?,?,?,?,?,?)", t.Name, t.Subject, t.Body, now(), t.Lang, t.Reminder); err != nil {
				return err
			}
		} else {
			res, err := tx.ExecContext(ctx, "UPDATE templates SET name=?, subject=?, body=?, updated_at=?, lang=?, reminder=? WHERE id=?", t.Name, t.Subject, t.Body, now(), t.Lang, t.Reminder, t.ID)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return ErrNotFound
			}
		}
		return a.audit(ctx, tx, who, "template.save", fmt.Sprintf("template %d", t.ID), "")
	})
	return t.ID, err
}

func (a *App) DeleteTemplate(ctx context.Context, who Actor, id int64) error {
	if !who.Admin() || who.Via == ViaMCP {
		return ErrForbidden
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM templates WHERE id=?", id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return a.audit(ctx, tx, who, "template.delete", fmt.Sprintf("template %d", id), "")
	})
}

// IncentiveTotals adds up incentives by what has happened to them, in pence.
type IncentiveTotals struct{ Owed, Given int64 }

func Pounds(pence int64) string { return fmt.Sprintf("£%d.%02d", pence/100, pence%100) }

// AllIncentives covers every study the actor belongs to.
func (a *App) AllIncentives(ctx context.Context, who Actor) ([]IncentiveRow, IncentiveTotals, error) {
	var t IncentiveTotals
	if who.Via == ViaMCP {
		return nil, t, ErrForbidden
	}
	clause, args := studyClause(who)
	list, err := a.incentives(ctx, "study_id IN (SELECT s.id FROM studies s WHERE "+clause+")", args...)
	for _, x := range list {
		switch x.Status {
		case "due", "approved":
			t.Owed += x.Pence
		case "given":
			t.Given += x.Pence
		}
	}
	return list, t, err
}

func (a *App) IncentivesCSV(ctx context.Context, who Actor) (string, error) {
	list, _, err := a.AllIncentives(ctx, who)
	if err != nil {
		return "", err
	}
	rows := [][]string{{"study", "participant", "pounds", "kind", "status", "reference", "updated"}}
	for _, x := range list {
		rows = append(rows, []string{StudyRef(x.StudyID), x.Ref(), strings.TrimPrefix(x.Amount(), "£"), safeCell(x.Kind), x.Status, safeCell(x.Reference), x.UpdatedAt})
	}
	return toCSV(rows), a.Log(ctx, who, "incentive.export", "incentives", fmt.Sprintf("%d records", len(list)))
}

// restedOn says when someone who has taken part can be asked again, or "" if they
// can be now. The longer rest counts: the one asked for by the study they would
// join, or by the one they took part in.
func (a *App) restedOn(ctx context.Context, studyID, pid int64) (string, error) {
	past, err := all[struct {
		StudyID int64  `db:"study_id"`
		Last    string `db:"last"`
	}](ctx, a.DB, "SELECT study_id, max(starts_at) AS last FROM slots WHERE participant_id=? AND study_id<>? AND status='done' GROUP BY study_id", pid, studyID)
	if err != nil || len(past) == 0 {
		return "", err
	}
	here, err := a.StudyPolicy(ctx, studyID)
	if err != nil {
		return "", err
	}
	var until time.Time
	for _, x := range past {
		there, err := a.StudyPolicy(ctx, x.StudyID)
		if err != nil {
			return "", err
		}
		days := max(here.Int("rest_days"), there.Int("rest_days"))
		last, _ := time.Parse(stamp, x.Last)
		if t := last.AddDate(0, 0, days); days > 0 && t.After(until) {
			until = t
		}
	}
	if !until.After(time.Now()) {
		return "", nil
	}
	return until.In(a.Zone).Format("2 January 2006"), nil
}

// AddPanel puts everyone in a panel into a study, apart from people who cannot
// be contacted, are resting, or are already in it.
func (a *App) AddPanel(ctx context.Context, who Actor, studyID, panelID int64) (added, left int, err error) {
	if who.Via == ViaMCP {
		return 0, 0, ErrForbidden
	}
	s, err := a.Study(ctx, who, studyID)
	if err != nil {
		return 0, 0, err
	}
	if s.Status == "closed" {
		return 0, 0, UserErr("This study is closed")
	}
	_, members, err := a.Panel(ctx, who, panelID)
	if errors.Is(err, ErrNotFound) {
		return 0, 0, UserErr("Choose a panel")
	}
	if err != nil {
		return 0, 0, err
	}
	var ids []int64
	for _, p := range members {
		rest, err := a.restedOn(ctx, studyID, p.ID)
		if err != nil {
			return 0, 0, err
		}
		if p.Status == "active" && rest == "" {
			ids = append(ids, p.ID)
		}
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			ok, err := a.joinStudy(ctx, tx, who, s, id)
			if err != nil {
				return err
			}
			if ok {
				added++
			}
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return added, len(members) - added, nil
}

// joinStudy adds one person. It returns false if they were already in the study.
func (a *App) joinStudy(ctx context.Context, tx *sql.Tx, who Actor, s Study, pid int64) (bool, error) {
	res, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO study_people(study_id,participant_id,added_at) VALUES(?,?,?)", s.ID, pid, now())
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	return true, a.audit(ctx, tx, who, "study.add_person", ParticipantRef(pid), s.Ref())
}

// SetStages moves several people at once, or none of them if one cannot move.
func (a *App) SetStages(ctx context.Context, who Actor, studyID int64, pids []int64, stage string) error {
	if len(pids) == 0 {
		return UserErr("Choose at least one person")
	}
	if !slices.Contains(Stages, stage) {
		return UserErr("Choose a stage")
	}
	for _, pid := range pids {
		p, err := a.Person(ctx, who, studyID, pid)
		if errors.Is(err, ErrNotFound) {
			return UserErr(ParticipantRef(pid) + " is not in this study")
		}
		if err != nil {
			return err
		}
		if p.Stage == "withdrawn" {
			return UserErr(p.Ref() + " has withdrawn from this study. Nobody was moved.")
		}
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		for _, pid := range pids {
			if err := a.setStage(ctx, tx, who, studyID, pid, stage); err != nil {
				return err
			}
		}
		return nil
	})
}

// CopyStudy starts a new draft with the same purpose, screener and consent form.
// People, ethics and gatekeeper decisions belong to the original and stay there.
// Its rules are kept too, unless they are looser than this person could choose.
func (a *App) CopyStudy(ctx context.Context, who Actor, id int64) (int64, error) {
	if who.Via == ViaMCP {
		return 0, ErrForbidden
	}
	s, err := a.Study(ctx, who, id)
	if err != nil {
		return 0, err
	}
	rules, err := a.copyRules(ctx, who, id)
	if err != nil {
		return 0, err
	}
	qs, err := a.Questions(ctx, id)
	if err != nil {
		return 0, err
	}
	forms, err := a.ConsentForms(ctx, id)
	if err != nil {
		return 0, err
	}
	surveys, err := a.Surveys(ctx, who, id)
	if err != nil {
		return 0, err
	}
	for _, v := range surveys {
		more, err := a.SurveyQuestions(ctx, v.ID)
		if err != nil {
			return 0, err
		}
		qs = append(qs, more...)
	}
	var made int64
	err = a.tx(ctx, func(tx *sql.Tx) error {
		if made, err = insert(ctx, tx, "INSERT INTO studies(title,purpose,method,target,controller,lawful_basis,ai_allowed,screener_token,created_at) VALUES(?,?,?,?,?,?,?,?,?)",
			clean("Copy of "+s.Title, 200), s.Purpose, s.Method, s.Target, s.Controller, s.LawfulBasis, s.AIAllowed, NewToken(), now()); err != nil {
			return err
		}
		if err := saveRules(ctx, tx, made, rules); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO study_members VALUES(?,?)", made, who.UserID); err != nil {
			return err
		}
		copied := map[int64]int64{}
		for _, v := range surveys {
			if copied[v.ID], err = insert(ctx, tx, "INSERT INTO surveys(study_id,title,intro,repeats,created_at) VALUES(?,?,?,?,?)", made, v.Title, v.Intro, v.Repeats, now()); err != nil {
				return err
			}
		}
		// The new title still needs translating.
		if _, err := tx.ExecContext(ctx, "INSERT INTO translations(owner,lang,source,text) SELECT ?,lang,source,text FROM translations WHERE owner=?", StudyRef(made), s.Ref()); err != nil {
			return err
		}
		for _, q := range qs {
			if q.SurveyID.Valid {
				q.SurveyID.Int64 = copied[q.SurveyID.Int64]
			}
			if q.Sensitive && !rules.On("sensitive_questions") {
				continue
			}
			if _, err := insert(ctx, tx, "INSERT INTO questions(study_id,label,kind,options,accept,required,sensitive,survey_id) VALUES(?,?,?,?,?,?,?,?)", made, q.Label, q.Kind, q.Options, q.Accept, q.Required, q.Sensitive, q.SurveyID); err != nil {
				return err
			}
		}
		if len(forms) > 0 {
			f := forms[0]
			if _, err := insert(ctx, tx, "INSERT INTO consent_forms(study_id,version,title,info,statements,published_at) VALUES(?,1,?,?,?,?)", made, f.Title, f.Info, f.StatementsJ, now()); err != nil {
				return err
			}
		}
		return a.audit(ctx, tx, who, "study.create", StudyRef(made), "copied from "+s.Ref())
	})
	return made, err
}
