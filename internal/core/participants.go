package core

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Identity is everything that says who a participant is. It is stored encrypted.
type Identity struct {
	Name        string `json:"name"`
	Email       string `json:"email"`
	Phone       string `json:"phone"`
	AccessNeeds string `json:"access_needs"`
	Notes       string `json:"notes"`
}

type Participant struct {
	ID          int64          `db:"id"`
	IdentityEnc []byte         `db:"identity_enc"`
	EmailIndex  sql.NullString `db:"email_index"`
	Role        string         `db:"role"`
	Affiliation string         `db:"affiliation"`
	Region      string         `db:"region"`
	Tags        string         `db:"tags"`
	Status      string         `db:"status"`
	AIOk        string         `db:"ai_ok"`
	AINoAt      string         `db:"ai_no_at"` // when they last refused AI, here or in any study
	Source      string         `db:"source"`
	CreatedAt   string         `db:"created_at"`
	ReviewAt    string         `db:"review_at"`
	Studies     int64          `db:"studies"`
	Identity
}

func (p Participant) Ref() string { return ParticipantRef(p.ID) }

func ParticipantRef(id int64) string { return fmt.Sprintf("P-%04d", id) }
func StudyRef(id int64) string       { return fmt.Sprintf("S-%03d", id) }

// ParseRef reads "P-0012", "S-003" or a bare number.
func ParseRef(prefix, s string) (int64, error) {
	s = strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(s)), prefix+"-")
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 1 {
		return 0, UserErr(fmt.Sprintf("%q is not a reference. Use the form %s-0001.", s, prefix))
	}
	return n, nil
}

type ParticipantInput struct {
	Identity
	Role, Affiliation, Region, Tags, AIOk, Source string
}

func (in *ParticipantInput) clean() error {
	in.Name, in.Phone = clean(in.Name, 200), clean(in.Phone, 40)
	in.AccessNeeds, in.Notes = clean(in.AccessNeeds, 4000), clean(in.Notes, 8000)
	in.Role, in.Affiliation, in.Region = clean(in.Role, 100), clean(in.Affiliation, 100), clean(in.Region, 100)
	var tags []string
	for t := range strings.SplitSeq(clean(in.Tags, 500), ",") {
		if t = strings.TrimSpace(t); t != "" {
			tags = append(tags, t)
		}
	}
	in.Tags = strings.Join(tags, ", ")
	if in.AIOk != "yes" && in.AIOk != "no" {
		in.AIOk = "unasked"
	}
	if in.Name == "" {
		return UserErr("Enter a name. A nickname or initials will do.")
	}
	if in.Email = strings.TrimSpace(in.Email); in.Email != "" {
		addr, ok := validEmail(in.Email)
		if !ok {
			return UserErr("That email address is not valid")
		}
		in.Email = addr
	}
	return nil
}

func identityContext(id int64) string { return fmt.Sprintf("participant:%d", id) }

func (a *App) sealIdentity(id int64, i Identity) []byte {
	b, _ := json.Marshal(i)
	return a.Keys.Seal(identityContext(id), string(b))
}

func (a *App) openIdentity(p *Participant) error {
	if len(p.IdentityEnc) == 0 {
		return nil
	}
	s, err := a.Keys.Open(identityContext(p.ID), p.IdentityEnc)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(s), &p.Identity)
}

func nullable(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

// addParticipant returns the existing record's id, with created false, when the email is known.
func (a *App) addParticipant(ctx context.Context, tx *sql.Tx, who Actor, in ParticipantInput) (id int64, created bool, err error) {
	if err := in.clean(); err != nil {
		return 0, false, err
	}
	idx := a.Keys.EmailIndex(in.Email)
	if idx != "" {
		old, err := one[num](ctx, tx, "SELECT id AS n FROM participants WHERE email_index=?", idx)
		if err == nil {
			return old.N, false, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return 0, false, err
		}
	}
	p, err := a.Policy(ctx)
	if err != nil {
		return 0, false, err
	}
	id, err = insert(ctx, tx, "INSERT INTO participants(email_index,role,affiliation,region,tags,ai_ok,source,created_at,review_at) VALUES(?,?,?,?,?,?,?,?,?)",
		nullable(idx), in.Role, in.Affiliation, in.Region, in.Tags, in.AIOk, in.Source, now(), monthsFrom(time.Now(), p.Int("retention_months")))
	if err != nil {
		return 0, false, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE participants SET identity_enc=? WHERE id=?", a.sealIdentity(id, in.Identity), id); err != nil {
		return 0, false, err
	}
	if err := a.refuseAI(ctx, tx, who, id, in.AIOk); err != nil {
		return 0, false, err
	}
	return id, true, a.audit(ctx, tx, who, "participant.create", ParticipantRef(id), in.Source)
}

func (a *App) CreateParticipant(ctx context.Context, who Actor, in ParticipantInput) (int64, error) {
	p, err := a.Policy(ctx)
	if err != nil {
		return 0, err
	}
	// A researcher who could not then see the record would be writing blind.
	if who.UserID == 0 || (!who.Admin() && !p.On("researcher_all_participants")) || !a.seesContact(who, p) {
		return 0, ErrForbidden
	}
	in.Source = "added by hand"
	var id int64
	err = a.tx(ctx, func(tx *sql.Tx) error {
		var created bool
		var err error
		id, created, err = a.addParticipant(ctx, tx, who, in)
		if err == nil && !created {
			return UserErr(fmt.Sprintf("%s already has that email address", ParticipantRef(id)))
		}
		return err
	})
	return id, err
}

func (a *App) seesContact(who Actor, p Policy) bool { return who.Admin() || p.On("researcher_contact") }

// visibleClause limits a participants query to those the actor may see.
func (a *App) visibleClause(who Actor, p Policy) (string, []any) {
	if who.Admin() || p.On("researcher_all_participants") {
		return "1=1", nil
	}
	return "p.id IN (SELECT sp.participant_id FROM study_people sp JOIN study_members m ON m.study_id=sp.study_id WHERE m.user_id=?)", []any{who.UserID}
}

const participantColumns = "p.*, (SELECT count(*) FROM study_people sp WHERE sp.participant_id=p.id) AS studies"

// Participant loads one record. Identity is blank when the actor may not see it.
func (a *App) Participant(ctx context.Context, who Actor, id int64) (Participant, error) {
	policy, err := a.Policy(ctx)
	if err != nil {
		return Participant{}, err
	}
	clause, args := a.visibleClause(who, policy)
	p, err := one[Participant](ctx, a.DB, "SELECT "+participantColumns+" FROM participants p WHERE p.id=? AND "+clause, append([]any{id}, args...)...)
	if err != nil {
		return p, err
	}
	if a.seesContact(who, policy) {
		err = a.openIdentity(&p)
	}
	return p, err
}

// Participants lists records matching every word of q, newest first. Names are
// encrypted, so the search runs in memory after decryption.
func (a *App) Participants(ctx context.Context, who Actor, q, status string) ([]Participant, error) {
	policy, err := a.Policy(ctx)
	if err != nil {
		return nil, err
	}
	clause, args := a.visibleClause(who, policy)
	list, err := all[Participant](ctx, a.DB, "SELECT "+participantColumns+" FROM participants p WHERE "+clause+" ORDER BY p.id DESC", args...)
	if err != nil {
		return nil, err
	}
	words := strings.Fields(strings.ToLower(q))
	out := list[:0]
	for _, p := range list {
		if status == "" && p.Status == "erased" || status != "" && p.Status != status {
			continue
		}
		if a.seesContact(who, policy) {
			if err := a.openIdentity(&p); err != nil {
				return nil, err
			}
		}
		hay := strings.ToLower(strings.Join([]string{p.Ref(), p.Name, p.Email, p.Phone, p.Role, p.Affiliation, p.Region, p.Tags}, "\n"))
		match := true
		for _, w := range words {
			match = match && strings.Contains(hay, w)
		}
		if match {
			out = append(out, p)
		}
	}
	return out, nil
}

func (a *App) UpdateParticipant(ctx context.Context, who Actor, id int64, in ParticipantInput) error {
	policy, err := a.Policy(ctx)
	if err != nil {
		return err
	}
	p, err := a.Participant(ctx, who, id)
	if err != nil {
		return err
	}
	if !a.seesContact(who, policy) {
		return ErrForbidden
	}
	if p.Status == "erased" {
		return UserErr("This record has been erased")
	}
	if err := in.clean(); err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		idx := a.Keys.EmailIndex(in.Email)
		if idx != "" {
			n, err := count(ctx, tx, "SELECT count(*) AS n FROM participants WHERE email_index=? AND id<>?", idx, id)
			if err != nil {
				return err
			}
			if n > 0 {
				return UserErr("Another participant already has that email address")
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE participants SET identity_enc=?, email_index=?, role=?, affiliation=?, region=?, tags=?, ai_ok=? WHERE id=?",
			a.sealIdentity(id, in.Identity), nullable(idx), in.Role, in.Affiliation, in.Region, in.Tags, in.AIOk, id); err != nil {
			return err
		}
		detail := ""
		if in.AIOk != p.AIOk {
			if err := a.refuseAI(ctx, tx, who, id, in.AIOk); err != nil {
				return err
			}
			detail = "AI processing: " + p.AIOk + " to " + in.AIOk
		}
		return a.audit(ctx, tx, who, "participant.update", p.Ref(), detail)
	})
}

func (a *App) SetParticipantStatus(ctx context.Context, who Actor, id int64, status string) error {
	p, err := a.Participant(ctx, who, id)
	if err != nil {
		return err
	}
	if p.Status == "erased" {
		return UserErr("This record has been erased")
	}
	if status != "active" && status != "paused" && status != "do_not_contact" {
		return UserErr("Choose a status")
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE participants SET status=? WHERE id=?", status, id); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "participant.status", p.Ref(), p.Status+" to "+status)
	})
}

// KeepParticipant records a decision to hold a record for longer.
func (a *App) KeepParticipant(ctx context.Context, who Actor, id int64, reason string) error {
	if !who.Admin() {
		return ErrForbidden
	}
	if reason = clean(reason, 300); reason == "" {
		return UserErr("Say why the record is still needed. The reason goes in the audit log, so leave out names.")
	}
	policy, err := a.Policy(ctx)
	if err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE participants SET review_at=? WHERE id=? AND status<>'erased'", monthsFrom(time.Now(), policy.Int("retention_months")), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return a.audit(ctx, tx, who, "participant.keep", ParticipantRef(id), reason)
	})
}

// Erase removes everything that identifies a person or records what they said.
// The number stays, with the fact of consent, so that past study records still add up.
func (a *App) Erase(ctx context.Context, who Actor, id int64, confirm string) error {
	if !who.Admin() || who.Via == ViaMCP {
		return ErrForbidden
	}
	p, err := a.Participant(ctx, who, id)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(confirm), p.Ref()) {
		return UserErr("Type " + p.Ref() + " to confirm")
	}
	return a.erasing(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			"UPDATE participants SET identity_enc=NULL, email_index=NULL, role='', affiliation='', region='', tags='', source='', ai_ok='no', status='erased' WHERE id=?",
			"UPDATE study_people SET answers_enc=NULL, token_hash=NULL, token_enc=NULL WHERE participant_id=?",
			"UPDATE consents SET signature_enc=NULL WHERE participant_id=?",
			"UPDATE slots SET participant_id=NULL, status='open' WHERE participant_id=? AND status='booked'",
			"UPDATE incentives SET reference='' WHERE participant_id=?",
			"DELETE FROM messages WHERE participant_id=?",
			"DELETE FROM panel_members WHERE participant_id=?",
			"DELETE FROM contacts WHERE participant_id=?",
			"DELETE FROM survey_answers WHERE participant_id=?",
			"UPDATE requests SET note_enc=NULL WHERE participant_id=?",
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		// Files are kept elsewhere, so where they are is held until someone deletes them.
		if err := filesDueNow(ctx, tx, "participant_id=?", id); err != nil {
			return err
		}
		if err := a.scrubProposals(ctx, tx, p.Ref()); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "participant.erase", p.Ref(), "")
	})
}

type ExportStudy struct {
	Study      string         `json:"study"`
	Title      string         `json:"title"`
	Stage      string         `json:"stage"`
	Added      string         `json:"added"`
	Answers    []Answer       `json:"screener_answers"`
	Consents   []ConsentView  `json:"consent"`
	Sessions   []SlotView     `json:"sessions"`
	Incentives []IncentiveRow `json:"incentives"`
	Messages   []MessageView  `json:"messages"`
	Files      []FileLink     `json:"files_held_elsewhere"`
	Surveys    []SurveyAnswer `json:"survey_answers"`
	Language   string         `json:"language"`
}

type Export struct {
	Reference    string        `json:"reference"`
	Identity     Identity      `json:"identity"`
	Role         string        `json:"role"`
	Affiliation  string        `json:"affiliation"`
	Region       string        `json:"region"`
	Tags         string        `json:"tags"`
	Status       string        `json:"status"`
	AIProcessing string        `json:"ai_processing"`
	Source       string        `json:"source"`
	Created      string        `json:"created"`
	ReviewDue    string        `json:"review_due"`
	Panels       []string      `json:"panels"`
	Contacts     []Contact     `json:"other_contact"`
	Requests     []DataRequest `json:"data_requests"`
	Studies      []ExportStudy `json:"studies"`
}

// Export gathers everything held about one person, for a subject access request.
func (a *App) Export(ctx context.Context, who Actor, id int64) (Export, error) {
	if !who.Admin() || who.Via == ViaMCP {
		return Export{}, ErrForbidden
	}
	p, err := a.Participant(ctx, who, id)
	if err != nil {
		return Export{}, err
	}
	out := Export{Reference: p.Ref(), Identity: p.Identity, Role: p.Role, Affiliation: p.Affiliation, Region: p.Region, Tags: p.Tags,
		Status: p.Status, AIProcessing: p.AIOk, Source: p.Source, Created: p.CreatedAt, ReviewDue: p.ReviewAt}
	panels, err := all[Panel](ctx, a.DB, "SELECT * FROM panels WHERE id IN (SELECT panel_id FROM panel_members WHERE participant_id=?)", id)
	if err != nil {
		return out, err
	}
	for _, x := range panels {
		out.Panels = append(out.Panels, x.Name)
	}
	if out.Contacts, err = a.Contacts(ctx, who, id); err != nil {
		return out, err
	}
	if out.Requests, err = a.requests(ctx, "participant_id=?", id); err != nil {
		return out, err
	}
	studies, err := a.ParticipantStudies(ctx, who, id)
	if err != nil {
		return out, err
	}
	for _, s := range studies {
		person, err := a.Person(ctx, who, s.ID, id)
		if err != nil {
			return out, err
		}
		es := ExportStudy{Study: s.Ref(), Title: s.Title, Stage: person.Stage, Added: person.AddedAt, Language: person.Lang, Answers: person.Answers}
		if es.Consents, err = a.consents(ctx, "c.study_id=? AND c.participant_id=?", s.ID, id); err != nil {
			return out, err
		}
		if es.Sessions, err = a.slots(ctx, "s.study_id=? AND s.participant_id=?", s.ID, id); err != nil {
			return out, err
		}
		if es.Incentives, err = a.incentives(ctx, "study_id=? AND participant_id=?", s.ID, id); err != nil {
			return out, err
		}
		if es.Messages, err = a.messages(ctx, "study_id=? AND participant_id=?", s.ID, id); err != nil {
			return out, err
		}
		if es.Files, err = a.files(ctx, "study_id=? AND participant_id=?", s.ID, id); err != nil {
			return out, err
		}
		if es.Surveys, err = a.surveyAnswers(ctx, "r.study_id=? AND r.participant_id=?", s.ID, id); err != nil {
			return out, err
		}
		out.Studies = append(out.Studies, es)
	}
	return out, a.Log(ctx, who, "participant.export", p.Ref(), "subject access")
}

var csvHeader = []string{"name", "email", "phone", "role", "affiliation", "region", "tags", "access_needs", "notes", "ai_processing"}

// Import adds participants from CSV. It is all or nothing, so a bad row can be fixed and the file tried again.
func (a *App) Import(ctx context.Context, who Actor, r io.Reader) (added, known int, err error) {
	if !who.Admin() {
		return 0, 0, ErrForbidden
	}
	c := csv.NewReader(r)
	c.TrimLeadingSpace = true
	head, err := c.Read()
	if err != nil {
		return 0, 0, UserErr("The file is empty or is not a CSV")
	}
	col := map[string]int{}
	for i, h := range head {
		col[strings.ReplaceAll(strings.ToLower(strings.Trim(h, "\ufeff ")), " ", "_")] = i
	}
	if _, ok := col["name"]; !ok {
		return 0, 0, UserErr("The first row must hold column names, and one must be \"name\"")
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		for line := 2; ; line++ {
			rec, err := c.Read()
			if errors.Is(err, io.EOF) {
				return nil
			}
			if err != nil {
				return UserErr(fmt.Sprintf("Row %d could not be read: check its commas and quotes", line))
			}
			get := func(k string) string {
				if i, ok := col[k]; ok && i < len(rec) {
					return rec[i]
				}
				return ""
			}
			_, created, err := a.addParticipant(ctx, tx, who, ParticipantInput{
				Identity: Identity{Name: get("name"), Email: get("email"), Phone: get("phone"), AccessNeeds: get("access_needs"), Notes: get("notes")},
				Role:     get("role"), Affiliation: get("affiliation"), Region: get("region"), Tags: get("tags"),
				AIOk: strings.ToLower(strings.TrimSpace(get("ai_processing"))), Source: "CSV import",
			})
			if err != nil {
				var ue UserErr
				if errors.As(err, &ue) {
					return UserErr(fmt.Sprintf("Row %d: %s. Nothing was imported.", line, ue))
				}
				return err
			}
			if created {
				added++
			} else {
				known++
			}
		}
	})
	if err != nil {
		return 0, 0, err
	}
	return added, known, nil
}

func (a *App) ExportCSV(ctx context.Context, who Actor, w io.Writer) error {
	policy, err := a.Policy(ctx)
	if err != nil {
		return err
	}
	if who.Via == ViaMCP || !who.Admin() && !(policy.On("researcher_export") && policy.On("researcher_contact")) {
		return ErrForbidden
	}
	list, err := a.Participants(ctx, who, "", "")
	if err != nil {
		return err
	}
	if err := a.Log(ctx, who, "participant.export_all", "participants", fmt.Sprintf("%d records", len(list))); err != nil {
		return err
	}
	c := csv.NewWriter(w)
	c.Write(append([]string{"reference"}, csvHeader...))
	for _, p := range list {
		row := []string{p.Ref(), p.Name, p.Email, p.Phone, p.Role, p.Affiliation, p.Region, p.Tags, p.AccessNeeds, p.Notes, p.AIOk}
		for i, v := range row {
			row[i] = safeCell(v)
		}
		c.Write(row)
	}
	c.Flush()
	return c.Error()
}

// safeCell stops a leading = + - or @ running as a formula when opened in a spreadsheet.
func safeCell(v string) string {
	if v != "" && strings.ContainsRune("=+-@\t\r", rune(v[0])) {
		return "'" + v
	}
	return v
}

type Panel struct {
	ID          int64  `db:"id"`
	Name        string `db:"name"`
	Description string `db:"description"`
	Privacy     string `db:"privacy"`
	Token       string `db:"token"`
	Open        bool   `db:"open"`
	CreatedAt   string `db:"created_at"`
	Members     int64  `db:"members"`
}

const panelColumns = "x.*, (SELECT count(*) FROM panel_members m WHERE m.panel_id=x.id) AS members"

// Panels are run by administrators; researchers who may see every participant can read them.
func (a *App) panelAccess(ctx context.Context, who Actor, write bool) error {
	p, err := a.Policy(ctx)
	if err != nil {
		return err
	}
	if who.Admin() || !write && p.On("researcher_all_participants") {
		return nil
	}
	return ErrForbidden
}

func (a *App) Panels(ctx context.Context, who Actor) ([]Panel, error) {
	if err := a.panelAccess(ctx, who, false); err != nil {
		return nil, err
	}
	return all[Panel](ctx, a.DB, "SELECT "+panelColumns+" FROM panels x ORDER BY x.name")
}

func (a *App) Panel(ctx context.Context, who Actor, id int64) (Panel, []Participant, error) {
	if err := a.panelAccess(ctx, who, false); err != nil {
		return Panel{}, nil, err
	}
	x, err := one[Panel](ctx, a.DB, "SELECT "+panelColumns+" FROM panels x WHERE x.id=?", id)
	if err != nil {
		return x, nil, err
	}
	members, err := all[Participant](ctx, a.DB, "SELECT "+participantColumns+" FROM participants p JOIN panel_members m ON m.participant_id=p.id WHERE m.panel_id=? ORDER BY m.joined_at DESC", id)
	if err != nil {
		return x, nil, err
	}
	policy, err := a.Policy(ctx)
	if err != nil {
		return x, nil, err
	}
	for i := range members {
		if a.seesContact(who, policy) {
			if err := a.openIdentity(&members[i]); err != nil {
				return x, nil, err
			}
		}
	}
	return x, members, nil
}

func (a *App) SavePanel(ctx context.Context, who Actor, x Panel) (int64, error) {
	if err := a.panelAccess(ctx, who, true); err != nil {
		return 0, err
	}
	x.Name, x.Description, x.Privacy = clean(x.Name, 120), clean(x.Description, 4000), clean(x.Privacy, 8000)
	if x.Name == "" {
		return 0, UserErr("Give the panel a name")
	}
	if x.Open && x.Privacy == "" {
		return 0, UserErr("Write the privacy information before opening the sign-up form")
	}
	err := a.tx(ctx, func(tx *sql.Tx) error {
		action := "panel.update"
		if x.ID == 0 {
			action = "panel.create"
			var err error
			if x.ID, err = insert(ctx, tx, "INSERT INTO panels(name,token,created_at) VALUES('',?,?)", NewToken(), now()); err != nil {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, "UPDATE panels SET name=?, description=?, privacy=?, open=? WHERE id=?", x.Name, x.Description, x.Privacy, x.Open, x.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return a.audit(ctx, tx, who, action, fmt.Sprintf("panel %d", x.ID), map[bool]string{true: "open", false: "closed"}[x.Open])
	})
	return x.ID, err
}

func (a *App) SetPanelMember(ctx context.Context, who Actor, panelID int64, ref string, in bool) error {
	if err := a.panelAccess(ctx, who, true); err != nil {
		return err
	}
	id, err := ParseRef("P", ref)
	if err != nil {
		return err
	}
	p, err := a.Participant(ctx, who, id)
	if err != nil || p.Status == "erased" {
		return UserErr("There is no participant " + ParticipantRef(id))
	}
	if _, err := one[Panel](ctx, a.DB, "SELECT "+panelColumns+" FROM panels x WHERE x.id=?", panelID); err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		action, q, args := "panel.remove", "DELETE FROM panel_members WHERE panel_id=? AND participant_id=?", []any{panelID, id}
		if in {
			action, q, args = "panel.add", "INSERT OR IGNORE INTO panel_members VALUES(?,?,?)", append(args, now())
		}
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, action, p.Ref(), fmt.Sprintf("panel %d", panelID))
	})
}
