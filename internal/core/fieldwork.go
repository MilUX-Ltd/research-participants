package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Statement is one line of a consent form that a participant answers.
type Statement struct {
	Text string `json:"text"`
	Kind string `json:"kind"` // required, optional or ai
}

type ConsentForm struct {
	ID          int64  `db:"id"`
	StudyID     int64  `db:"study_id"`
	Version     int    `db:"version"`
	Title       string `db:"title"`
	Info        string `db:"info"`
	StatementsJ string `db:"statements"`
	PublishedAt string `db:"published_at"`
}

func (f ConsentForm) Statements() []Statement {
	var s []Statement
	json.Unmarshal([]byte(f.StatementsJ), &s)
	return s
}

// ConsentForms lists versions, newest first.
func (a *App) ConsentForms(ctx context.Context, studyID int64) ([]ConsentForm, error) {
	return all[ConsentForm](ctx, a.DB, "SELECT * FROM consent_forms WHERE study_id=? ORDER BY version DESC", studyID)
}

// PublishConsent adds a new version. Earlier versions stay as they were agreed to.
func (a *App) PublishConsent(ctx context.Context, who Actor, studyID int64, title, info string, sts []Statement) error {
	s, err := a.Study(ctx, who, studyID)
	if err != nil {
		return err
	}
	title, info = clean(title, 200), clean(info, 20000)
	var keep []Statement
	required, ai := false, 0
	for _, st := range sts {
		if st.Text = clean(st.Text, 1000); st.Text == "" {
			continue
		}
		switch st.Kind {
		case "required":
			required = true
		case "ai":
			ai++
		case "optional":
		default:
			return UserErr("Choose what kind of statement each one is")
		}
		keep = append(keep, st)
	}
	if title == "" || info == "" || !required {
		return UserErr("A consent form needs a title, information about the research, and at least one statement that must be agreed")
	}
	if ai > 1 {
		return UserErr("Use one statement for AI processing, so that the answer is clear")
	}
	body, _ := json.Marshal(keep)
	return a.tx(ctx, func(tx *sql.Tx) error {
		v, err := count(ctx, tx, "SELECT COALESCE(max(version),0)+1 AS n FROM consent_forms WHERE study_id=?", studyID)
		if err != nil {
			return err
		}
		if _, err := insert(ctx, tx, "INSERT INTO consent_forms(study_id,version,title,info,statements,published_at) VALUES(?,?,?,?,?,?)", studyID, v, title, info, string(body), now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "consent.publish", s.Ref(), fmt.Sprintf("version %d", v))
	})
}

type ConsentView struct {
	ID           int64             `db:"id" json:"-"`
	StudyID      int64             `db:"study_id" json:"-"`
	Participant  int64             `db:"participant_id" json:"-"`
	Version      int               `db:"version" json:"form_version"`
	Status       string            `db:"status" json:"status"`
	AnswersJ     string            `db:"answers" json:"-"`
	AI           string            `db:"ai" json:"ai_processing"`
	SignatureEnc []byte            `db:"signature_enc" json:"-"`
	Method       string            `db:"method" json:"method"`
	RecordedBy   string            `db:"recorded_by" json:"recorded_by"`
	DecidedAt    string            `db:"decided_at" json:"decided_at"`
	WithdrawnAt  string            `db:"withdrawn_at" json:"withdrawn_at,omitempty"`
	Lang         string            `db:"lang" json:"language"`
	ShownJ       string            `db:"shown" json:"-"`
	Shown        json.RawMessage   `json:"words_shown,omitempty"`
	Signature    string            `json:"signature,omitempty"`
	Answers      map[string]string `json:"answers"`
}

func (c ConsentView) Ref() string { return ParticipantRef(c.Participant) }

func (a *App) consents(ctx context.Context, where string, args ...any) ([]ConsentView, error) {
	list, err := all[ConsentView](ctx, a.DB, `SELECT c.id, c.study_id, c.participant_id, f.version, c.status, c.answers, c.ai, c.signature_enc, c.method, c.recorded_by, c.decided_at, c.withdrawn_at, c.lang, c.shown
		FROM consents c JOIN consent_forms f ON f.id=c.form_id WHERE `+where+" ORDER BY c.id DESC", args...)
	for i := range list {
		c := &list[i]
		if c.Signature, err = a.Keys.Open(personContext("signature", c.StudyID, c.Participant), c.SignatureEnc); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(c.AnswersJ), &c.Answers); err != nil {
			return nil, err
		}
		if c.ShownJ != "" {
			c.Shown = json.RawMessage(c.ShownJ)
		}
	}
	return list, err
}

// Consents is the study's consent register, newest first. Signatures are names,
// so they are shown only to people who may see names.
func (a *App) Consents(ctx context.Context, who Actor, studyID int64) ([]ConsentView, error) {
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return nil, err
	}
	policy, err := a.Policy(ctx)
	if err != nil {
		return nil, err
	}
	list, err := a.consents(ctx, "c.study_id=?", studyID)
	if !a.seesContact(who, policy) || who.Via == ViaMCP {
		for i := range list {
			list[i].Signature = ""
		}
	}
	return list, err
}

// Decide records a consent decision against the newest form, and the language it was read in.
func (a *App) Decide(ctx context.Context, who Actor, s Study, p Person, version int, method string, answers []string, signature, lang string) error {
	if p.Status == "erased" {
		return UserErr("This record has been erased")
	}
	if s.Status != "recruiting" && s.Status != "fieldwork" {
		return UserErr("This study is not taking consent at the moment")
	}
	forms, err := a.ConsentForms(ctx, s.ID)
	if err != nil {
		return err
	}
	if len(forms) == 0 {
		return UserErr("This study has no consent form yet")
	}
	form := forms[0]
	if version != 0 && version != form.Version {
		return UserErr("The consent form has changed since this page was opened. Read the new version and answer again.")
	}
	shown := ""
	if lang = a.Langs.Get(lang).Code; lang != "en" {
		offered, err := a.Offered(ctx, s.Ref(), ConsentPart(s, forms))
		if err != nil {
			return err
		}
		if offered[lang] == nil {
			return UserErr("The consent form has changed since this page was opened. Read the new version and answer again.")
		}
		shown = shownWords(form, offered[lang])
	}
	sts := form.Statements()
	given, ai, status := map[string]string{}, "unasked", "given"
	for i, st := range sts {
		v := ""
		if i < len(answers) {
			v = answers[i]
		}
		if v != "yes" && v != "no" {
			return UserErr("Answer yes or no to every statement")
		}
		given[st.Text] = v
		if st.Kind == "required" && v == "no" {
			status = "declined"
		}
		if st.Kind == "ai" {
			ai = v
		}
	}
	if signature = clean(signature, 200); signature == "" {
		return UserErr("Type a name to sign the form")
	}
	body, _ := json.Marshal(given)
	return a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := insert(ctx, tx, "INSERT INTO consents(study_id,participant_id,form_id,status,answers,ai,signature_enc,method,recorded_by,decided_at,lang,shown) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)",
			s.ID, p.ID, form.ID, status, string(body), ai, a.Keys.Seal(personContext("signature", s.ID, p.ID), signature), method, who.Label(), now(), lang, shown); err != nil {
			return err
		}
		if err := setLang(ctx, tx, s.ID, p.ID, lang); err != nil {
			return err
		}
		// Agreeing to AI for one study does not extend to others, but a refusal does.
		if err := a.refuseAI(ctx, tx, who, p.ID, ai); err != nil {
			return err
		}
		if err := a.audit(ctx, tx, who, "consent."+status, p.Ref(), fmt.Sprintf("%s version %d, AI processing: %s", s.Ref(), form.Version, ai)); err != nil {
			return err
		}
		if status == "declined" {
			if err := a.freeSlots(ctx, tx, s.ID, p.ID); err != nil {
				return err
			}
			return a.setStage(ctx, tx, who, s.ID, p.ID, "declined")
		}
		if p.Stage == "withdrawn" || p.Stage == "declined" {
			return a.setStage(ctx, tx, who, s.ID, p.ID, "shortlisted")
		}
		return nil
	})
}

// setLang remembers the language someone uses, for their page and their reminders.
func setLang(ctx context.Context, tx *sql.Tx, studyID, pid int64, lang string) error {
	_, err := tx.ExecContext(ctx, "UPDATE study_people SET lang=? WHERE study_id=? AND participant_id=?", lang, studyID, pid)
	return err
}

func (a *App) freeSlots(ctx context.Context, tx *sql.Tx, studyID, pid int64) error {
	_, err := tx.ExecContext(ctx, "UPDATE slots SET participant_id=NULL, status='open' WHERE study_id=? AND participant_id=? AND status='booked'", studyID, pid)
	return err
}

// Withdraw ends someone's part in a study: consent is marked withdrawn, their
// screener and survey answers go, any booked session is freed, and files become due for deletion.
func (a *App) Withdraw(ctx context.Context, who Actor, studyID, pid int64) error {
	return a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE consents SET status='withdrawn', withdrawn_at=? WHERE study_id=? AND participant_id=? AND status='given'", now(), studyID, pid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE study_people SET answers_enc=NULL WHERE study_id=? AND participant_id=?", studyID, pid); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM survey_answers WHERE study_id=? AND participant_id=?", studyID, pid); err != nil {
			return err
		}
		if err := a.freeSlots(ctx, tx, studyID, pid); err != nil {
			return err
		}
		if err := filesDueNow(ctx, tx, "study_id=? AND participant_id=?", studyID, pid); err != nil {
			return err
		}
		return a.setStage(ctx, tx, who, studyID, pid, "withdrawn")
	})
}

type SlotView struct {
	ID          int64         `db:"id" json:"-"`
	StudyID     int64         `db:"study_id" json:"-"`
	StartsAt    string        `db:"starts_at" json:"starts_at"`
	Minutes     int           `db:"minutes" json:"minutes"`
	Location    string        `db:"location" json:"location"`
	Participant sql.NullInt64 `db:"participant_id" json:"-"`
	Status      string        `db:"status" json:"status"`
	RemindedAt  string        `db:"reminded_at" json:"-"` // or "late"
}

func (s SlotView) Ref() string {
	if !s.Participant.Valid {
		return ""
	}
	return ParticipantRef(s.Participant.Int64)
}

func (s SlotView) Start() time.Time {
	t, _ := time.Parse(stamp, s.StartsAt)
	return t
}

func (a *App) slots(ctx context.Context, where string, args ...any) ([]SlotView, error) {
	return all[SlotView](ctx, a.DB, "SELECT s.* FROM slots s WHERE "+where+" ORDER BY s.starts_at, s.id", args...)
}

func (a *App) Slots(ctx context.Context, who Actor, studyID int64) ([]SlotView, error) {
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return nil, err
	}
	return a.slots(ctx, "s.study_id=?", studyID)
}

// OpenSlots are the future slots a participant may choose from.
func (a *App) OpenSlots(ctx context.Context, studyID int64) ([]SlotView, error) {
	return a.slots(ctx, "s.study_id=? AND s.status='open' AND s.starts_at>?", studyID, now())
}

func (a *App) PersonSlots(ctx context.Context, studyID, pid int64) ([]SlotView, error) {
	return a.slots(ctx, "s.study_id=? AND s.participant_id=? AND s.status='booked'", studyID, pid)
}

// UpcomingSlots are booked sessions in studies the actor belongs to.
func (a *App) UpcomingSlots(ctx context.Context, who Actor) ([]SlotView, error) {
	clause, args := studyClause(who)
	return all[SlotView](ctx, a.DB, "SELECT x.* FROM slots x JOIN studies s ON s.id=x.study_id WHERE x.status='booked' AND x.starts_at>? AND "+clause+" ORDER BY x.starts_at LIMIT 10",
		append([]any{time.Now().UTC().Add(-2 * time.Hour).Format(stamp)}, args...)...)
}

// AddSlot takes a local time as typed into the form, in the kit's time zone.
func (a *App) AddSlot(ctx context.Context, who Actor, studyID int64, starts string, minutes int, location string) error {
	s, err := a.Study(ctx, who, studyID)
	if err != nil {
		return err
	}
	t, err := time.ParseInLocation("2006-01-02T15:04", starts, a.Zone)
	if err != nil {
		return UserErr("Enter the date and time as 2030-05-01T10:00")
	}
	if minutes < 5 || minutes > 600 {
		return UserErr("A session can last from 5 to 600 minutes")
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		id, err := insert(ctx, tx, "INSERT INTO slots(study_id,starts_at,minutes,location) VALUES(?,?,?,?)", studyID, t.UTC().Format(stamp), minutes, clean(location, 300))
		if err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "session.create", s.Ref(), fmt.Sprintf("session %d", id))
	})
}

func (a *App) slot(ctx context.Context, studyID, id int64) (SlotView, error) {
	return one[SlotView](ctx, a.DB, "SELECT s.* FROM slots s WHERE s.id=? AND s.study_id=?", id, studyID)
}

// Book puts a person in an open slot, moving them out of any other they hold.
func (a *App) Book(ctx context.Context, who Actor, p Person, slotID int64) error {
	policy, err := a.StudyPolicy(ctx, p.StudyID)
	if err != nil {
		return err
	}
	if p.Status == "erased" || p.Status == "do_not_contact" || p.Stage == "withdrawn" || p.Stage == "declined" {
		if who.Via == ViaParticipant {
			return UserErr("You cannot book a session for this study. Ask the research team.")
		}
		return UserErr(p.Ref() + " is not available for a session")
	}
	// Participants always consent before they book for themselves.
	if p.Consent != "given" && (who.Via == ViaParticipant || policy.On("require_consent") && who.Via == ViaMCP) {
		return UserErr("Give consent before booking a session")
	}
	slot, err := a.slot(ctx, p.StudyID, slotID)
	if err != nil {
		return err
	}
	if who.Via == ViaParticipant && slot.StartsAt <= now() {
		return UserErr("That session has already started. Choose another.")
	}
	// Someone who books this close to the session does not need reminding of it.
	reminded := ""
	if slot.StartsAt <= reminderEdge(policy) {
		reminded = "late"
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if err := a.freeSlots(ctx, tx, p.StudyID, p.ID); err != nil {
			return err
		}
		res, err := tx.ExecContext(ctx, "UPDATE slots SET participant_id=?, status='booked', reminded_at=? WHERE id=? AND study_id=? AND status='open'", p.ID, reminded, slotID, p.StudyID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return UserErr("That session has just been taken. Choose another.")
		}
		if err := a.audit(ctx, tx, who, "session.book", p.Ref(), fmt.Sprintf("%s session %d", StudyRef(p.StudyID), slotID)); err != nil {
			return err
		}
		return a.setStage(ctx, tx, who, p.StudyID, p.ID, "booked")
	})
}

// SetSlot records what happened to a session.
func (a *App) SetSlot(ctx context.Context, who Actor, studyID, id int64, status string) error {
	s, err := a.Study(ctx, who, studyID)
	if err != nil {
		return err
	}
	slot, err := a.slot(ctx, studyID, id)
	if err != nil {
		return err
	}
	if !slices.Contains([]string{"open", "done", "no_show", "cancelled"}, status) {
		return UserErr("Choose what happened")
	}
	if (status == "done" || status == "no_show") && !slot.Participant.Valid {
		return UserErr("Nobody is booked into that session")
	}
	if status == "done" {
		policy, err := a.StudyPolicy(ctx, studyID)
		if err != nil {
			return err
		}
		p, err := a.Person(ctx, who, studyID, slot.Participant.Int64)
		if err != nil {
			return err
		}
		if policy.On("require_consent") && p.Consent != "given" {
			return UserErr("Record " + p.Ref() + "'s consent before marking the session as done")
		}
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		q := "UPDATE slots SET status=? WHERE id=?"
		if status == "open" {
			q = "UPDATE slots SET status=?, participant_id=NULL WHERE id=?"
		}
		if _, err := tx.ExecContext(ctx, q, status, id); err != nil {
			return err
		}
		if err := a.audit(ctx, tx, who, "session."+status, s.Ref(), fmt.Sprintf("session %d", id)); err != nil {
			return err
		}
		if status == "done" {
			return a.setStage(ctx, tx, who, studyID, slot.Participant.Int64, "took_part")
		}
		return nil
	})
}

type IncentiveRow struct {
	ID          int64  `db:"id" json:"-"`
	StudyID     int64  `db:"study_id" json:"-"`
	Participant int64  `db:"participant_id" json:"-"`
	Pence       int64  `db:"pence" json:"pence"`
	Kind        string `db:"kind" json:"kind"`
	Status      string `db:"status" json:"status"`
	Reference   string `db:"reference" json:"reference"`
	UpdatedAt   string `db:"updated_at" json:"updated_at"`
}

func (i IncentiveRow) Ref() string    { return ParticipantRef(i.Participant) }
func (i IncentiveRow) Amount() string { return Pounds(i.Pence) }

func (a *App) incentives(ctx context.Context, where string, args ...any) ([]IncentiveRow, error) {
	return all[IncentiveRow](ctx, a.DB, "SELECT * FROM incentives WHERE "+where+" ORDER BY id DESC", args...)
}

func (a *App) Incentives(ctx context.Context, who Actor, studyID int64) ([]IncentiveRow, error) {
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return nil, err
	}
	return a.incentives(ctx, "study_id=?", studyID)
}

func (a *App) AddIncentive(ctx context.Context, who Actor, studyID, pid int64, amount, kind string) error {
	p, err := a.Person(ctx, who, studyID, pid)
	if err != nil {
		return err
	}
	pounds, err := strconv.ParseFloat(strings.TrimPrefix(strings.TrimSpace(amount), "£"), 64)
	if err != nil || !(pounds > 0 && pounds <= 10000) {
		return UserErr("Enter an amount in pounds, such as 40.00")
	}
	if kind = clean(kind, 100); kind == "" {
		return UserErr("Say what kind of incentive it is, such as a voucher")
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := insert(ctx, tx, "INSERT INTO incentives(study_id,participant_id,pence,kind,updated_at) VALUES(?,?,?,?,?)", studyID, pid, int64(math.Round(pounds*100)), kind, now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "incentive.due", p.Ref(), fmt.Sprintf("%s, £%.2f", StudyRef(studyID), pounds))
	})
}

func (a *App) SetIncentive(ctx context.Context, who Actor, studyID, id int64, status, reference string) error {
	if who.Via == ViaMCP {
		return ErrForbidden
	}
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return err
	}
	row, err := one[IncentiveRow](ctx, a.DB, "SELECT * FROM incentives WHERE id=? AND study_id=?", id, studyID)
	if err != nil {
		return err
	}
	policy, err := a.StudyPolicy(ctx, studyID)
	if err != nil {
		return err
	}
	needs := policy.On("incentive_approval")
	switch {
	case row.Status == "given" || row.Status == "declined":
		return UserErr("This incentive is already settled")
	case status == "approved" && !who.Admin():
		return UserErr("An administrator approves incentives")
	case status == "given" && needs && row.Status != "approved":
		return UserErr("An administrator needs to approve this incentive first")
	case status != "approved" && status != "given" && status != "declined":
		return UserErr("Choose what to do with the incentive")
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE incentives SET status=?, reference=?, updated_at=? WHERE id=?", status, clean(reference, 200), now(), id); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "incentive."+status, row.Ref(), StudyRef(studyID))
	})
}

type MessageView struct {
	ID          int64  `db:"id" json:"-"`
	StudyID     int64  `db:"study_id" json:"-"`
	Participant int64  `db:"participant_id" json:"-"`
	SubjectEnc  []byte `db:"subject_enc" json:"-"`
	BodyEnc     []byte `db:"body_enc" json:"-"`
	Status      string `db:"status" json:"status"`
	Error       string `db:"error" json:"error,omitempty"`
	Author      string `db:"author" json:"author"`
	CreatedAt   string `db:"created_at" json:"created_at"`
	SentAt      string `db:"sent_at" json:"sent_at"`
	Lang        string `db:"lang" json:"language"`
	Subject     string `json:"subject"`
	Body        string `json:"body"`
}

func (m MessageView) Ref() string { return ParticipantRef(m.Participant) }

func (a *App) messages(ctx context.Context, where string, args ...any) ([]MessageView, error) {
	list, err := all[MessageView](ctx, a.DB, "SELECT * FROM messages WHERE "+where+" ORDER BY id DESC", args...)
	for i := range list {
		m := &list[i]
		c := personContext("message", m.StudyID, m.Participant)
		if m.Subject, err = a.Keys.Open(c, m.SubjectEnc); err != nil {
			return nil, err
		}
		if m.Body, err = a.Keys.Open(c, m.BodyEnc); err != nil {
			return nil, err
		}
	}
	return list, err
}

func (a *App) Messages(ctx context.Context, who Actor, studyID int64) ([]MessageView, error) {
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return nil, err
	}
	return a.messages(ctx, "study_id=?", studyID)
}

// Placeholders that a message may use. They are filled in only when it is sent.
var Placeholders = []string{"{{name}}", "{{study}}", "{{link}}", "{{session}}"}

var placeholderRE = regexp.MustCompile(`\{\{[^}]*\}\}`)

// wording tidies a subject and message, and refuses a placeholder that would never be filled.
func wording(subject, body string, allowed []string) (string, string, error) {
	subject, body = clean(strings.ReplaceAll(subject, "\n", " "), 200), clean(body, 20000)
	if subject == "" || body == "" {
		return "", "", UserErr("Write a subject and a message")
	}
	for _, x := range placeholderRE.FindAllString(subject+body, -1) {
		if !slices.Contains(allowed, x) {
			return "", "", UserErr(x + " is not a placeholder. Use " + strings.Join(allowed, ", ") + ".")
		}
	}
	return subject, body, nil
}

// DraftMessage prepares one message per person. Nothing is sent. The language
// decides how a session date is written.
func (a *App) DraftMessage(ctx context.Context, who Actor, studyID int64, pids []int64, subject, body, lang string) error {
	if len(pids) == 0 {
		return UserErr("Choose at least one person")
	}
	subject, body, err := wording(subject, body, Placeholders)
	if err != nil {
		return err
	}
	for _, pid := range pids {
		p, err := a.Person(ctx, who, studyID, pid)
		if errors.Is(err, ErrNotFound) {
			return UserErr(ParticipantRef(pid) + " is not in this study")
		}
		if err != nil {
			return err
		}
		if err := contactable(p); err != nil {
			return err
		}
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		for _, pid := range pids {
			if _, err := a.addDraft(ctx, tx, who, studyID, pid, subject, body, a.Langs.Get(lang).Code); err != nil {
				return err
			}
		}
		return nil
	})
}

func (a *App) addDraft(ctx context.Context, tx *sql.Tx, who Actor, studyID, pid int64, subject, body, lang string) (int64, error) {
	c := personContext("message", studyID, pid)
	id, err := insert(ctx, tx, "INSERT INTO messages(study_id,participant_id,subject_enc,body_enc,lang,author,created_at) VALUES(?,?,?,?,?,?,?)",
		studyID, pid, a.Keys.Seal(c, subject), a.Keys.Seal(c, body), lang, who.Label(), now())
	if err != nil {
		return 0, err
	}
	return id, a.audit(ctx, tx, who, "message.draft", ParticipantRef(pid), StudyRef(studyID))
}

func contactable(p Person) error {
	if p.Status != "active" {
		return UserErr(p.Ref() + " must not be contacted: " + Words(p.Status))
	}
	if p.Stage == "withdrawn" {
		return UserErr(p.Ref() + " has withdrawn and must not be contacted")
	}
	return nil
}

type ReadyMessage struct {
	MessageView
	To string
}

// Render fills in the placeholders, for a person who is about to send the message.
func (a *App) Render(ctx context.Context, who Actor, studyID, id int64) (ReadyMessage, error) {
	policy, err := a.Policy(ctx)
	if err != nil {
		return ReadyMessage{}, err
	}
	if who.Via == ViaMCP || !a.seesContact(who, policy) {
		return ReadyMessage{}, ErrForbidden
	}
	s, err := a.Study(ctx, who, studyID)
	if err != nil {
		return ReadyMessage{}, err
	}
	list, err := a.messages(ctx, "id=? AND study_id=?", id, studyID)
	if err != nil {
		return ReadyMessage{}, err
	}
	if len(list) == 0 {
		return ReadyMessage{}, ErrNotFound
	}
	m := ReadyMessage{MessageView: list[0]}
	p, err := a.Person(ctx, who, studyID, m.Participant)
	if err != nil {
		return m, err
	}
	if m.Status == "sent" || m.Status == "sent_by_hand" {
		return m, nil // as written; the details it was filled with may have changed since
	}
	if err := contactable(p); err != nil {
		return m, err
	}
	m.To = p.Email
	link, session := "", ""
	if strings.Contains(m.Subject+m.Body, "{{link}}") {
		if link, err = a.Link(ctx, who, studyID, p.ID); err != nil {
			return m, err
		}
	}
	if strings.Contains(m.Subject+m.Body, "{{session}}") {
		slots, err := a.PersonSlots(ctx, studyID, p.ID)
		if err != nil {
			return m, err
		}
		if len(slots) == 0 {
			return m, UserErr(p.Ref() + " has no session booked, so {{session}} cannot be filled in")
		}
		session = a.Langs.Get(m.Lang).When(slots[0].Start().In(a.Zone))
	}
	fill := strings.NewReplacer("{{name}}", p.Name, "{{study}}", s.Title, "{{link}}", link, "{{session}}", session)
	m.Subject, m.Body = fill.Replace(m.Subject), fill.Replace(m.Body)
	return m, nil
}

// deliver emails a message, unless someone has sent it by hand, and says how it went.
func (a *App) deliver(policy Policy, ref, to, subject, body string, byHand bool) (status, problem string, err error) {
	if byHand {
		return "sent_by_hand", "", nil
	}
	if !policy.On("outbound_email") || a.Mailer == nil {
		return "", "", UserErr("The kit does not send email here. Copy the message into your own mail system, then mark it as sent.")
	}
	if to == "" {
		return "", "", UserErr(ref + " has no email address")
	}
	if err := a.Mailer.Send(to, subject, body); err != nil {
		return "failed", "The mail server did not accept the message", nil
	}
	return "sent", "", nil
}

// Send emails a draft, or records that it was sent by hand.
func (a *App) Send(ctx context.Context, who Actor, studyID, id int64, byHand bool) error {
	m, err := a.Render(ctx, who, studyID, id)
	if err != nil {
		return err
	}
	if m.Status != "draft" && m.Status != "failed" {
		return UserErr("This message has already been sent")
	}
	policy, err := a.StudyPolicy(ctx, studyID)
	if err != nil {
		return err
	}
	status, problem, err := a.deliver(policy, m.Ref(), m.To, m.Subject, m.Body, byHand)
	if err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		sent := now()
		if status == "failed" {
			sent = ""
		}
		if _, err := tx.ExecContext(ctx, "UPDATE messages SET status=?, error=?, sent_at=? WHERE id=?", status, problem, sent, id); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "message."+status, m.Ref(), StudyRef(studyID))
	})
}

func (a *App) DeleteDraft(ctx context.Context, who Actor, studyID, id int64) error {
	if _, err := a.Study(ctx, who, studyID); err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM messages WHERE id=? AND study_id=? AND status IN ('draft','failed')", id, studyID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return a.audit(ctx, tx, who, "message.delete", StudyRef(studyID), fmt.Sprintf("message %d", id))
	})
}

// Due lists what has passed its review date.
func (a *App) Due(ctx context.Context, who Actor) ([]Participant, []Study, error) {
	if !who.Admin() {
		return nil, nil, ErrForbidden
	}
	people, err := all[Participant](ctx, a.DB, "SELECT "+participantColumns+" FROM participants p WHERE p.status<>'erased' AND p.review_at<=? ORDER BY p.review_at", now())
	if err != nil {
		return nil, nil, err
	}
	for i := range people {
		if err := a.openIdentity(&people[i]); err != nil {
			return nil, nil, err
		}
	}
	studies, err := all[Study](ctx, a.DB, "SELECT "+studyColumns+" FROM studies s WHERE s.review_at<>'' AND s.review_at<=? AND s.purged_at='' ORDER BY s.review_at", now())
	return people, studies, err
}

// Purge deletes a closed study's personal data and keeps the bare record of consent.
func (a *App) Purge(ctx context.Context, who Actor, id int64, confirm string) error {
	if !who.Admin() || who.Via == ViaMCP {
		return ErrForbidden
	}
	s, err := a.Study(ctx, who, id)
	if err != nil {
		return err
	}
	if s.Status != "closed" {
		return UserErr("Close the study first")
	}
	if !strings.EqualFold(strings.TrimSpace(confirm), s.Ref()) {
		return UserErr("Type " + s.Ref() + " to confirm")
	}
	return a.erasing(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			"UPDATE study_people SET answers_enc=NULL, token_hash=NULL, token_enc=NULL WHERE study_id=?",
			"UPDATE consents SET signature_enc=NULL WHERE study_id=?",
			"DELETE FROM messages WHERE study_id=?",
			"DELETE FROM slots WHERE study_id=?",
			"DELETE FROM survey_answers WHERE study_id=?",
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		if err := filesDueNow(ctx, tx, "study_id=?", id); err != nil {
			return err
		}
		if err := a.scrubProposals(ctx, tx, s.Ref()); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE studies SET purged_at=? WHERE id=?", now(), id); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "study.purge", s.Ref(), "")
	})
}
