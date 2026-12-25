package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type Panel struct {
	ID          int64  `db:"id"`
	Name        string `db:"name"`
	Description string `db:"description"`
	Privacy     string `db:"privacy"`
	Token       string `db:"token"`
	Open        bool   `db:"open"`
	Approve     bool   `db:"approve"` // everyone who signs up waits for a decision
	CreatedAt   string `db:"created_at"`
	Members     int64  `db:"members"`
	Waiting     int64  `db:"waiting"`
}

const panelColumns = `x.*, (SELECT count(*) FROM panel_members m WHERE m.panel_id=x.id AND m.state='member') AS members,
	(SELECT count(*) FROM panel_members m WHERE m.panel_id=x.id AND m.state='waiting') AS waiting`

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

// Panel returns a panel and its members, without anyone waiting or declined.
func (a *App) Panel(ctx context.Context, who Actor, id int64) (Panel, []Participant, error) {
	if err := a.panelAccess(ctx, who, false); err != nil {
		return Panel{}, nil, err
	}
	x, err := one[Panel](ctx, a.DB, "SELECT "+panelColumns+" FROM panels x WHERE x.id=?", id)
	if err != nil {
		return x, nil, err
	}
	members, err := all[Participant](ctx, a.DB, "SELECT "+participantColumns+" FROM participants p JOIN panel_members m ON m.participant_id=p.id WHERE m.panel_id=? AND m.state='member' ORDER BY m.joined_at DESC", id)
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
		res, err := tx.ExecContext(ctx, "UPDATE panels SET name=?, description=?, privacy=?, open=?, approve=? WHERE id=?", x.Name, x.Description, x.Privacy, x.Open, x.Approve, x.ID)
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
			action, q, args = "panel.add", "INSERT INTO panel_members(panel_id,participant_id,joined_at) VALUES(?,?,?) ON CONFLICT DO UPDATE SET state='member'", append(args, now())
		}
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return err
		}
		if !in {
			if _, err := tx.ExecContext(ctx, "DELETE FROM panel_messages WHERE panel_id=? AND participant_id=?", panelID, id); err != nil {
				return err
			}
		}
		return a.audit(ctx, tx, who, action, p.Ref(), fmt.Sprintf("panel %d", panelID))
	})
}

// Reviews says whether anyone who signs up may have to wait for a decision.
func (x Panel) Reviews(qs []Question) bool {
	return x.Approve || slices.ContainsFunc(qs, func(q Question) bool { return q.Accept != "" })
}

func (a *App) PanelQuestions(ctx context.Context, id int64) ([]Question, error) {
	return all[Question](ctx, a.DB, "SELECT * FROM panel_questions WHERE panel_id=? ORDER BY id", id)
}

func (a *App) AddPanelQuestion(ctx context.Context, who Actor, q Question) error {
	if _, err := a.ownPanel(ctx, who, q.PanelID); err != nil {
		return err
	}
	policy, err := a.Policy(ctx)
	if err != nil {
		return err
	}
	if q, err = checkQuestion(policy, q); err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		id, err := insert(ctx, tx, "INSERT INTO panel_questions(panel_id,label,kind,options,accept,required,sensitive) VALUES(?,?,?,?,?,?,?)", q.PanelID, q.Label, q.Kind, q.Options, q.Accept, q.Required, q.Sensitive)
		if err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "panel.add_question", PanelOwner(q.PanelID), fmt.Sprintf("question %d", id))
	})
}

func (a *App) DeletePanelQuestion(ctx context.Context, who Actor, panelID, id int64) error {
	if _, err := a.ownPanel(ctx, who, panelID); err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM panel_questions WHERE id=? AND panel_id=?", id, panelID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return a.audit(ctx, tx, who, "panel.delete_question", PanelOwner(panelID), fmt.Sprintf("question %d", id))
	})
}

// ownPanel loads a panel for someone who runs it, which is never an assistant.
func (a *App) ownPanel(ctx context.Context, who Actor, id int64) (Panel, error) {
	if !who.Admin() || who.Via == ViaMCP {
		return Panel{}, ErrForbidden
	}
	return one[Panel](ctx, a.DB, "SELECT "+panelColumns+" FROM panels x WHERE x.id=?", id)
}

func (a *App) PublicPanel(ctx context.Context, token string) (Panel, error) {
	p, err := a.Policy(ctx)
	if err != nil {
		return Panel{}, err
	}
	if !p.On("public_forms") {
		return Panel{}, ErrNotFound
	}
	return one[Panel](ctx, a.DB, "SELECT "+panelColumns+" FROM panels x WHERE x.token=? AND x.open=1", token)
}

// JoinPanel records a sign-up from the public form. Someone whose answers do not
// match waits for a person to decide, as everyone does if the panel says so.
func (a *App) JoinPanel(ctx context.Context, x Panel, in ParticipantInput, given map[int64][]string) error {
	who := Actor{Name: "visitor", Via: ViaPublic}
	qs, err := a.PanelQuestions(ctx, x.ID)
	if err != nil {
		return err
	}
	answers, outcome, err := judge(qs, given)
	if err != nil {
		return err
	}
	if strings.TrimSpace(in.Email) == "" {
		return UserErr("Enter an email address")
	}
	state := "member"
	if x.Approve || outcome != "qualifies" {
		state = "waiting"
	}
	in.Source = PanelOwner(x.ID)
	in.Fields = nil
	policy, err := a.Policy(ctx)
	if err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		id, created, err := a.addParticipant(ctx, tx, who, policy, in)
		if err != nil {
			return err
		}
		if !created {
			if err := a.refuseAI(ctx, tx, who, id, in.AIOk); err != nil {
				return err
			}
		}
		var sealed []byte
		if len(qs) == 0 {
			outcome = ""
		} else {
			body, _ := json.Marshal(answers)
			sealed = a.Keys.Seal(personContext("panel answers", x.ID, id), string(body))
		}
		// The first sign-up stands, so nobody can undo a decision by trying again.
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO panel_members(panel_id,participant_id,joined_at,state,outcome,answers_enc) VALUES(?,?,?,?,?,?)", x.ID, id, now(), state, outcome, sealed); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "panel.join", ParticipantRef(id), PanelOwner(x.ID))
	})
}

// SignUp is one person's place in one panel.
type SignUp struct {
	PanelID     int64    `db:"panel_id" json:"-"`
	Participant int64    `db:"participant_id" json:"-"`
	JoinedAt    string   `db:"joined_at" json:"signed_up"`
	State       string   `db:"state" json:"state"`
	Outcome     string   `db:"outcome" json:"-"`
	AnswersEnc  []byte   `db:"answers_enc" json:"-"`
	DecidedAt   string   `db:"decided_at" json:"decided,omitempty"`
	Panel       string   `db:"panel" json:"panel"`
	IdentityEnc []byte   `db:"identity_enc" json:"-"`
	Name        string   `json:"-"`
	Answers     []Answer `json:"answers"`
}

func (r SignUp) Ref() string { return ParticipantRef(r.Participant) }

func (a *App) signUps(ctx context.Context, where string, args ...any) ([]SignUp, error) {
	list, err := all[SignUp](ctx, a.DB, `SELECT m.*, x.name AS panel, p.identity_enc FROM panel_members m
		JOIN panels x ON x.id=m.panel_id JOIN participants p ON p.id=m.participant_id WHERE `+where+" ORDER BY m.joined_at, m.participant_id", args...)
	if err != nil {
		return nil, err
	}
	for i := range list {
		r := &list[i]
		p := Participant{ID: r.Participant, IdentityEnc: r.IdentityEnc}
		if err := a.openIdentity(&p); err != nil {
			return nil, err
		}
		r.Name = p.Name
		body, err := a.Keys.Open(personContext("panel answers", r.PanelID, r.Participant), r.AnswersEnc)
		if err != nil {
			return nil, err
		}
		if body != "" {
			if err := json.Unmarshal([]byte(body), &r.Answers); err != nil {
				return nil, err
			}
		}
	}
	return list, nil
}

// Undecided lists who is waiting and who was declined, for the person who decides.
func (a *App) Undecided(ctx context.Context, who Actor, panelID int64) ([]SignUp, error) {
	if _, err := a.ownPanel(ctx, who, panelID); err != nil {
		return nil, err
	}
	return a.signUps(ctx, "m.panel_id=? AND m.state<>'member'", panelID)
}

// SignUps lists a person's panels and what they answered.
func (a *App) SignUps(ctx context.Context, who Actor, pid int64) ([]SignUp, error) {
	if !who.Admin() || who.Via == ViaMCP {
		return nil, ErrForbidden
	}
	return a.signUps(ctx, "m.participant_id=?", pid)
}

// PanelsWaiting lists the panels with sign-ups to decide on.
func (a *App) PanelsWaiting(ctx context.Context, who Actor) ([]Panel, error) {
	if !who.Admin() {
		return nil, nil
	}
	list, err := a.Panels(ctx, who)
	return slices.DeleteFunc(list, func(x Panel) bool { return x.Waiting == 0 }), err
}

// DecideSignUps approves or declines sign-ups. A decision can be changed later.
func (a *App) DecideSignUps(ctx context.Context, who Actor, panelID int64, pids []int64, approve bool) error {
	if _, err := a.ownPanel(ctx, who, panelID); err != nil {
		return err
	}
	if len(pids) == 0 {
		return UserErr("Choose at least one person")
	}
	policy, err := a.Policy(ctx)
	if err != nil {
		return err
	}
	state := map[bool]string{true: "member", false: "declined"}[approve]
	return a.tx(ctx, func(tx *sql.Tx) error {
		for _, pid := range pids {
			res, err := tx.ExecContext(ctx, "UPDATE panel_members SET state=?, decided_at=? WHERE panel_id=? AND participant_id=?", state, now(), panelID, pid)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n == 0 {
				return UserErr(ParticipantRef(pid) + " has not signed up to this panel")
			}
			if err := reviewAfter(ctx, tx, policy, panelID, pid, approve); err != nil {
				return err
			}
			if err := a.audit(ctx, tx, who, "panel."+map[bool]string{true: "approve", false: "decline"}[approve], ParticipantRef(pid), PanelOwner(panelID)); err != nil {
				return err
			}
		}
		return nil
	})
}

// reviewAfter brings the review date forward for someone who is held only
// because of a sign-up that was declined, and puts it back if they are approved.
func reviewAfter(ctx context.Context, tx *sql.Tx, policy Policy, panelID, pid int64, approve bool) error {
	at := time.Now().UTC().AddDate(0, 0, policy.Int("declined_days")).Format(stamp)
	q := "UPDATE participants SET review_at=min(review_at,?) WHERE id=?"
	if approve {
		at, q = monthsFrom(time.Now(), policy.Int("retention_months")), "UPDATE participants SET review_at=max(review_at,?) WHERE id=?"
	}
	_, err := tx.ExecContext(ctx, q+` AND status<>'erased' AND source=?
		AND NOT EXISTS (SELECT 1 FROM study_people WHERE participant_id=participants.id)
		AND NOT EXISTS (SELECT 1 FROM panel_members WHERE participant_id=participants.id AND panel_id<>? AND state<>'declined')`,
		at, pid, PanelOwner(panelID), panelID)
	return err
}

// Who a panel message can go to.
var Audiences = []string{"member", "waiting", "declined"}

// PanelPlaceholders are the ones that make sense outside a study.
var PanelPlaceholders = []string{"{{name}}", "{{panel}}"}

type PanelMessage struct {
	ID          int64  `db:"id" json:"-"`
	PanelID     int64  `db:"panel_id" json:"-"`
	Participant int64  `db:"participant_id" json:"-"`
	Audience    string `db:"audience" json:"-"`
	SubjectEnc  []byte `db:"subject_enc" json:"-"`
	BodyEnc     []byte `db:"body_enc" json:"-"`
	Status      string `db:"status" json:"status"`
	Error       string `db:"error" json:"error,omitempty"`
	Author      string `db:"author" json:"author"`
	CreatedAt   string `db:"created_at" json:"created_at"`
	SentAt      string `db:"sent_at" json:"sent_at"`
	Subject     string `json:"subject"`
	Body        string `json:"body"`
	To          string `json:"-"`
}

func (m PanelMessage) Ref() string { return ParticipantRef(m.Participant) }

func (a *App) panelMessages(ctx context.Context, where string, args ...any) ([]PanelMessage, error) {
	list, err := all[PanelMessage](ctx, a.DB, "SELECT * FROM panel_messages WHERE "+where+" ORDER BY id DESC", args...)
	for i := range list {
		m := &list[i]
		c := personContext("panel message", m.PanelID, m.Participant)
		if m.Subject, err = a.Keys.Open(c, m.SubjectEnc); err != nil {
			return nil, err
		}
		if m.Body, err = a.Keys.Open(c, m.BodyEnc); err != nil {
			return nil, err
		}
	}
	return list, err
}

func (a *App) PanelMessages(ctx context.Context, who Actor, panelID int64) ([]PanelMessage, error) {
	if _, err := a.ownPanel(ctx, who, panelID); err != nil {
		return nil, err
	}
	return a.panelMessages(ctx, "panel_id=?", panelID)
}

// DraftPanelMessage prepares a copy for each person. Nothing is sent. People who
// must not be contacted are left out, as is anyone declined who has a message already.
func (a *App) DraftPanelMessage(ctx context.Context, who Actor, panelID int64, audience, subject, body string) (made, left int, err error) {
	if _, err := a.ownPanel(ctx, who, panelID); err != nil {
		return 0, 0, err
	}
	if !slices.Contains(Audiences, audience) {
		return 0, 0, UserErr("Choose who it is for")
	}
	if subject, body, err = wording(subject, body, PanelPlaceholders); err != nil {
		return 0, 0, err
	}
	people, err := all[Participant](ctx, a.DB, "SELECT "+participantColumns+` FROM participants p JOIN panel_members m ON m.participant_id=p.id
		WHERE m.panel_id=? AND m.state=? AND (m.state<>'declined' OR NOT EXISTS (SELECT 1 FROM panel_messages g
			WHERE g.panel_id=m.panel_id AND g.participant_id=m.participant_id AND g.audience='declined')) ORDER BY p.id`, panelID, audience)
	if err != nil {
		return 0, 0, err
	}
	err = a.tx(ctx, func(tx *sql.Tx) error {
		for _, p := range people {
			if p.Status != "active" {
				left++
				continue
			}
			c := personContext("panel message", panelID, p.ID)
			if _, err := insert(ctx, tx, "INSERT INTO panel_messages(panel_id,participant_id,audience,subject_enc,body_enc,author,created_at) VALUES(?,?,?,?,?,?,?)",
				panelID, p.ID, audience, a.Keys.Seal(c, subject), a.Keys.Seal(c, body), who.Label(), now()); err != nil {
				return err
			}
			if err := a.audit(ctx, tx, who, "panel.message_draft", p.Ref(), PanelOwner(panelID)); err != nil {
				return err
			}
			made++
		}
		if made == 0 {
			return UserErr("There is nobody to write to")
		}
		return nil
	})
	return made, left, err
}

// ReadyPanelMessage fills in the placeholders, for a person about to send it.
func (a *App) ReadyPanelMessage(ctx context.Context, who Actor, panelID, id int64) (PanelMessage, error) {
	x, err := a.ownPanel(ctx, who, panelID)
	if err != nil {
		return PanelMessage{}, err
	}
	list, err := a.panelMessages(ctx, "id=? AND panel_id=?", id, panelID)
	if err == nil && len(list) == 0 {
		err = ErrNotFound
	}
	if err != nil {
		return PanelMessage{}, err
	}
	m := list[0]
	if m.Status == "sent" || m.Status == "sent_by_hand" {
		return m, nil
	}
	p, err := a.Participant(ctx, who, m.Participant)
	if err != nil {
		return m, err
	}
	state, err := one[SignUp](ctx, a.DB, "SELECT state FROM panel_members WHERE panel_id=? AND participant_id=?", panelID, p.ID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return m, err
	}
	if state.State != m.Audience {
		return m, UserErr("This was written before " + p.Ref() + "'s place in the panel changed. Delete it.")
	}
	if err := contactable(Person{Participant: p}); err != nil {
		return m, err
	}
	m.To = p.Email
	fill := strings.NewReplacer("{{name}}", p.Name, "{{panel}}", x.Name)
	m.Subject, m.Body = fill.Replace(m.Subject), fill.Replace(m.Body)
	return m, nil
}

func (a *App) SendPanelMessage(ctx context.Context, who Actor, panelID, id int64, byHand bool) error {
	m, err := a.ReadyPanelMessage(ctx, who, panelID, id)
	if err != nil {
		return err
	}
	if m.Status != "draft" && m.Status != "failed" {
		return UserErr("This message has already been sent")
	}
	policy, err := a.Policy(ctx)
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
		if _, err := tx.ExecContext(ctx, "UPDATE panel_messages SET status=?, error=?, sent_at=? WHERE id=?", status, problem, sent, id); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "panel.message_"+status, m.Ref(), PanelOwner(panelID))
	})
}

// DeletePanelDrafts removes one draft, or all of them if id is 0.
func (a *App) DeletePanelDrafts(ctx context.Context, who Actor, panelID, id int64) error {
	if _, err := a.ownPanel(ctx, who, panelID); err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM panel_messages WHERE panel_id=? AND (?=0 OR id=?) AND status IN ('draft','failed')", panelID, id, id)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		if n == 0 {
			return ErrNotFound
		}
		return a.audit(ctx, tx, who, "panel.message_delete", PanelOwner(panelID), fmt.Sprintf("%d drafts", n))
	})
}
