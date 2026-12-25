package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
)

const (
	RoleAdmin      = "admin"
	RoleResearcher = "researcher"

	ViaWeb         = "web"
	ViaMCP         = "assistant"
	ViaParticipant = "participant"
	ViaCLI         = "command line"
	ViaPublic      = "public form"
)

// Actor is who is asking, and through which door. Every operation takes one.
type Actor struct {
	UserID    int64
	Name      string
	Role      string
	Via       string
	Assistant string // the connector token's name, when Via is ViaMCP
}

func (w Actor) Admin() bool { return w.Role == RoleAdmin }

// Label is how the actor appears in the audit log.
func (w Actor) Label() string {
	switch {
	case w.Assistant != "":
		return fmt.Sprintf("%s, for %s (user %d)", w.Assistant, w.Name, w.UserID)
	case w.UserID != 0:
		return fmt.Sprintf("%s (user %d)", w.Name, w.UserID)
	}
	return w.Name
}

type User struct {
	ID          int64  `db:"id"`
	Email       string `db:"email"`
	Name        string `db:"name"`
	Role        string `db:"role"`
	Password    string `db:"password"`
	TOTPEnc     []byte `db:"totp_enc"`
	TOTPOn      bool   `db:"totp_on"`
	TOTPStep    int64  `db:"totp_step"`
	Disabled    bool   `db:"disabled"`
	Failures    int    `db:"failures"`
	LockedUntil string `db:"locked_until"`
	CreatedAt   string `db:"created_at"`
	SSOSubject  string `db:"sso_subject"`
}

func (u User) Actor(via string) Actor {
	return Actor{UserID: u.ID, Name: u.Name, Role: u.Role, Via: via}
}

func (a *App) Policy(ctx context.Context) (Policy, error) {
	rows, err := all[struct {
		Key   string `db:"key"`
		Value string `db:"value"`
	}](ctx, a.DB, "SELECT key, CAST(value AS TEXT) AS value FROM settings WHERE key LIKE 'policy.%'")
	p := Policy{}
	for _, r := range rows {
		p[strings.TrimPrefix(r.Key, "policy.")] = r.Value
	}
	return p, err
}

// SetPolicy changes the given controls and records each change.
func (a *App) SetPolicy(ctx context.Context, who Actor, changes Policy) error {
	if !who.Admin() || who.Via == ViaMCP {
		return ErrForbidden
	}
	old, err := a.Policy(ctx)
	if err != nil {
		return err
	}
	for k, v := range changes {
		c := control(k)
		if c == nil {
			return UserErr("There is no setting called " + k)
		}
		if err := c.Check(v); err != nil {
			return err
		}
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		for _, c := range Controls {
			v, ok := changes[c.Key]
			if !ok || (old[c.Key] == v) {
				continue
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", "policy."+c.Key, v); err != nil {
				return err
			}
			if err := a.audit(ctx, tx, who, "policy.change", c.Key, old.Get(c.Key)+" to "+v); err != nil {
				return err
			}
		}
		return nil
	})
}

func (a *App) NeedsSetup(ctx context.Context) (bool, error) {
	n, err := count(ctx, a.DB, "SELECT count(*) AS n FROM users")
	return n == 0, err
}

// Setup creates the first administrator and applies a preset. It works once.
func (a *App) Setup(ctx context.Context, name, email, password, preset string) (User, error) {
	policy := PresetPolicy(preset)
	if policy == nil {
		return User{}, UserErr("Choose a starting point")
	}
	var id int64
	err := a.tx(ctx, func(tx *sql.Tx) error {
		n, err := count(ctx, tx, "SELECT count(*) AS n FROM users")
		if err != nil {
			return err
		}
		if n > 0 {
			return UserErr("This kit is already set up")
		}
		id, err = a.addUser(ctx, tx, Actor{Name: "setup", Via: ViaWeb}, name, email, password, RoleAdmin)
		return err
	})
	if err != nil {
		return User{}, err
	}
	u, err := a.User(ctx, id)
	if err != nil {
		return u, err
	}
	return u, a.SetPolicy(ctx, u.Actor(ViaWeb), policy)
}

func validEmail(s string) (string, bool) {
	m, err := mail.ParseAddress(strings.TrimSpace(s))
	if err != nil || m.Name != "" || len(m.Address) > 254 || strings.ContainsAny(m.Address, "\r\n") {
		return "", false
	}
	return m.Address, true
}

func checkNewPassword(pw string) error {
	if len([]rune(pw)) < 12 {
		return UserErr("Use a password of at least 12 characters. Three random words work well.")
	}
	if len(pw) > 256 {
		return UserErr("Use a password of at most 256 characters")
	}
	return nil
}

func (a *App) addUser(ctx context.Context, tx *sql.Tx, who Actor, name, email, password, role string) (int64, error) {
	name = clean(name, 100)
	addr, ok := validEmail(email)
	if name == "" || !ok {
		return 0, UserErr("Enter a name and a valid email address")
	}
	if role != RoleAdmin && role != RoleResearcher {
		return 0, UserErr("Choose administrator or researcher")
	}
	// Someone who will use single sign-on needs no password. None can then match.
	stored := ""
	if password != "" || a.SSO == nil {
		if err := checkNewPassword(password); err != nil {
			return 0, err
		}
		stored = HashPassword(password)
	}
	n, err := count(ctx, tx, "SELECT count(*) AS n FROM users WHERE email=?", addr)
	if err != nil {
		return 0, err
	}
	if n > 0 {
		return 0, UserErr("Someone already has that email address")
	}
	id, err := insert(ctx, tx, "INSERT INTO users(email,name,role,password,created_at) VALUES(?,?,?,?,?)", addr, name, role, stored, now())
	if err != nil {
		return 0, err
	}
	return id, a.audit(ctx, tx, who, "user.create", fmt.Sprintf("user %d", id), role)
}

func (a *App) CreateUser(ctx context.Context, who Actor, name, email, password, role string) error {
	if !who.Admin() {
		return ErrForbidden
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		_, err := a.addUser(ctx, tx, who, name, email, password, role)
		return err
	})
}

func (a *App) User(ctx context.Context, id int64) (User, error) {
	return one[User](ctx, a.DB, "SELECT * FROM users WHERE id=?", id)
}

func (a *App) Users(ctx context.Context, who Actor) ([]User, error) {
	if !who.Admin() {
		return nil, ErrForbidden
	}
	return all[User](ctx, a.DB, "SELECT * FROM users ORDER BY name")
}

// UpdateUser changes a colleague's role, disables them, or resets their sign-in.
func (a *App) UpdateUser(ctx context.Context, who Actor, id int64, action, value string) error {
	if !who.Admin() {
		return ErrForbidden
	}
	u, err := a.User(ctx, id)
	if err != nil {
		return err
	}
	if id == who.UserID && action != "password" {
		return UserErr("Ask another administrator to change your own account")
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		var err error
		switch action {
		case "role":
			if value != RoleAdmin && value != RoleResearcher {
				return UserErr("Choose administrator or researcher")
			}
			_, err = tx.ExecContext(ctx, "UPDATE users SET role=? WHERE id=?", value, id)
		case "disable":
			_, err = tx.ExecContext(ctx, "UPDATE users SET disabled=1 WHERE id=?", id)
		case "enable":
			_, err = tx.ExecContext(ctx, "UPDATE users SET disabled=0, failures=0, locked_until='' WHERE id=?", id)
		case "password":
			if err := checkNewPassword(value); err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, "UPDATE users SET password=?, failures=0, locked_until='' WHERE id=?", HashPassword(value), id)
		case "reset_mfa":
			_, err = tx.ExecContext(ctx, "UPDATE users SET totp_on=0, totp_enc=NULL WHERE id=?", id)
		case "reset_sso":
			_, err = tx.ExecContext(ctx, "UPDATE users SET sso_subject='' WHERE id=?", id)
		default:
			return UserErr("Unknown action")
		}
		if err != nil {
			return err
		}
		// A reset or a block also cuts off assistants, whose tokens someone else may hold.
		if action == "password" || action == "disable" {
			if _, err := tx.ExecContext(ctx, "UPDATE api_tokens SET revoked_at=? WHERE user_id=? AND revoked_at=''", now(), id); err != nil {
				return err
			}
		}
		// Anything that changes what a person may do ends their open sessions.
		if _, err := tx.ExecContext(ctx, "DELETE FROM web_sessions WHERE user_id=?", id); err != nil {
			return err
		}
		detail := ""
		if action == "role" {
			detail = u.Role + " to " + value
		}
		return a.audit(ctx, tx, who, "user."+action, fmt.Sprintf("user %d", id), detail)
	})
}

var errBadSignIn = UserErr("That email address and password do not match, or the account is locked. Wait 15 minutes after ten failed attempts.")

// dummyHash makes an unknown address take as long to refuse as a known one.
var dummyHash = HashPassword("no such user")

// SignIn checks a password and opens a session. The caller must still ask for
// the second step when MFAState says so.
func (a *App) SignIn(ctx context.Context, email, password string) (token string, err error) {
	u, err := one[User](ctx, a.DB, "SELECT * FROM users WHERE email=?", strings.TrimSpace(email))
	if errors.Is(err, ErrNotFound) {
		CheckPassword(dummyHash, password)
		return "", errBadSignIn
	}
	if err != nil {
		return "", err
	}
	good := CheckPassword(u.Password, password)
	if u.Disabled || u.LockedUntil > now() {
		return "", errBadSignIn
	}
	if !good {
		if err := a.signInFailed(ctx, u); err != nil {
			return "", err
		}
		return "", errBadSignIn
	}
	policy, err := a.Policy(ctx)
	if err != nil {
		return "", err
	}
	// Administrators keep their passwords, as the way in when the provider is down.
	if a.SSO != nil && u.Role != RoleAdmin && policy.Get("password_sign_in") == "administrators" {
		return "", UserErr("Use the " + a.SSO.Name + " button to sign in")
	}
	token = NewToken()
	err = a.tx(ctx, func(tx *sql.Tx) error {
		// A correct password clears the count only when no second step is still to come.
		if !u.TOTPOn {
			if _, err := tx.ExecContext(ctx, "UPDATE users SET failures=0, locked_until='' WHERE id=?", u.ID); err != nil {
				return err
			}
		}
		return a.openSession(ctx, tx, u, token, "signin.password", false)
	})
	return token, err
}

func (a *App) openSession(ctx context.Context, tx *sql.Tx, u User, token, action string, second bool) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM web_sessions WHERE created_at < ?", time.Now().UTC().Add(-12*time.Hour).Format(stamp)); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO web_sessions(hash,user_id,mfa_done,created_at,seen_at) VALUES(?,?,?,?,?)", HashToken(token), u.ID, second, now(), now()); err != nil {
		return err
	}
	return a.audit(ctx, tx, u.Actor(ViaWeb), action, fmt.Sprintf("user %d", u.ID), "")
}

func (a *App) signInFailed(ctx context.Context, u User) error {
	return a.tx(ctx, func(tx *sql.Tx) error {
		// Ten failures lock the account for 15 minutes.
		if _, err := tx.ExecContext(ctx, `UPDATE users SET
			locked_until = CASE WHEN failures >= 9 THEN ? ELSE locked_until END,
			failures = CASE WHEN failures >= 9 THEN 0 ELSE failures + 1 END WHERE id=?`,
			time.Now().UTC().Add(15*time.Minute).Format(stamp), u.ID); err != nil {
			return err
		}
		return a.audit(ctx, tx, Actor{Name: "unknown", Via: ViaWeb}, "signin.failed", fmt.Sprintf("user %d", u.ID), "")
	})
}

type WebSession struct {
	User    User
	MFADone bool
}

// Session finds a live session and moves its idle clock on.
func (a *App) Session(ctx context.Context, token string) (WebSession, error) {
	s, err := one[struct {
		UserID    int64  `db:"user_id"`
		MFADone   bool   `db:"mfa_done"`
		CreatedAt string `db:"created_at"`
		SeenAt    string `db:"seen_at"`
	}](ctx, a.DB, "SELECT user_id, mfa_done, created_at, seen_at FROM web_sessions WHERE hash=?", HashToken(token))
	if err != nil {
		return WebSession{}, err
	}
	p, err := a.Policy(ctx)
	if err != nil {
		return WebSession{}, err
	}
	t := time.Now().UTC()
	if s.SeenAt < t.Add(-time.Duration(p.Int("idle_minutes"))*time.Minute).Format(stamp) || s.CreatedAt < t.Add(-12*time.Hour).Format(stamp) {
		a.SignOut(ctx, token)
		return WebSession{}, ErrNotFound
	}
	u, err := a.User(ctx, s.UserID)
	if err != nil {
		return WebSession{}, err
	}
	if u.Disabled {
		return WebSession{}, ErrNotFound
	}
	if s.SeenAt < t.Add(-30*time.Second).Format(stamp) {
		if _, err := a.DB.ExecContext(ctx, "UPDATE web_sessions SET seen_at=? WHERE hash=?", now(), HashToken(token)); err != nil {
			return WebSession{}, err
		}
	}
	return WebSession{User: u, MFADone: s.MFADone}, nil
}

func (a *App) SignOut(ctx context.Context, token string) error {
	_, err := a.DB.ExecContext(ctx, "DELETE FROM web_sessions WHERE hash=?", HashToken(token))
	return err
}

// MFARequired says whether policy asks every user for a second step.
func (a *App) MFARequired(p Policy) bool {
	v := p.Get("mfa")
	return v == "always" || (v == "network" && a.Networked)
}

// StartMFA makes a new secret for the user to add to their authenticator app.
func (a *App) StartMFA(ctx context.Context, u User) (string, error) {
	if u.TOTPOn {
		return "", UserErr("The second sign-in step is already on")
	}
	if len(u.TOTPEnc) > 0 {
		return a.Keys.Open(fmt.Sprintf("totp:%d", u.ID), u.TOTPEnc)
	}
	secret := NewTOTPSecret()
	_, err := a.DB.ExecContext(ctx, "UPDATE users SET totp_enc=? WHERE id=?", a.Keys.Seal(fmt.Sprintf("totp:%d", u.ID), secret), u.ID)
	return secret, err
}

// FinishMFA checks a code, switches the step on if this is the first, and marks the session.
func (a *App) FinishMFA(ctx context.Context, u User, token, code string) error {
	if u.LockedUntil > now() {
		return errBadSignIn
	}
	secret, err := a.Keys.Open(fmt.Sprintf("totp:%d", u.ID), u.TOTPEnc)
	if err != nil {
		return err
	}
	step := checkTOTP(secret, code, time.Now(), u.TOTPStep)
	if secret == "" || step == 0 {
		if err := a.signInFailed(ctx, u); err != nil {
			return err
		}
		return UserErr("That code is not right, or it has been used. Wait for the next one and try again.")
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		// The step is checked again in the update so that two requests cannot share a code.
		res, err := tx.ExecContext(ctx, "UPDATE users SET totp_on=1, totp_step=?, failures=0, locked_until='' WHERE id=? AND totp_step<?", step, u.ID, step)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return UserErr("That code has been used. Wait for the next one.")
		}
		if _, err := tx.ExecContext(ctx, "UPDATE web_sessions SET mfa_done=1 WHERE hash=?", HashToken(token)); err != nil {
			return err
		}
		return a.audit(ctx, tx, u.Actor(ViaWeb), "signin.second_step", fmt.Sprintf("user %d", u.ID), "")
	})
}

func (a *App) ChangePassword(ctx context.Context, u User, keepToken, old, new string) error {
	if !CheckPassword(u.Password, old) {
		return UserErr("Your current password is not right")
	}
	if err := checkNewPassword(new); err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE users SET password=? WHERE id=?", HashPassword(new), u.ID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM web_sessions WHERE user_id=? AND hash<>?", u.ID, HashToken(keepToken)); err != nil {
			return err
		}
		return a.audit(ctx, tx, u.Actor(ViaWeb), "user.password", fmt.Sprintf("user %d", u.ID), "changed their own")
	})
}

type Token struct {
	ID        int64  `db:"id"`
	UserID    int64  `db:"user_id"`
	Name      string `db:"name"`
	Hash      string `db:"hash"`
	CreatedAt string `db:"created_at"`
	ExpiresAt string `db:"expires_at"`
	UsedAt    string `db:"used_at"`
	RevokedAt string `db:"revoked_at"`
}

func (t Token) Live() bool { return t.RevokedAt == "" && t.ExpiresAt > now() }

func (a *App) Tokens(ctx context.Context, userID int64) ([]Token, error) {
	return all[Token](ctx, a.DB, "SELECT * FROM api_tokens WHERE user_id=? ORDER BY id DESC", userID)
}

// CreateToken makes a connector token for the signed-in user. It is shown once.
func (a *App) CreateToken(ctx context.Context, who Actor, name string, days int) (string, error) {
	p, err := a.Policy(ctx)
	if err != nil {
		return "", err
	}
	if !p.On("ai_enabled") {
		return "", UserErr("AI assistants are switched off for this kit. An administrator can change that in Data and AI controls.")
	}
	name = clean(name, 60)
	if name == "" || days < 1 || days > 365 {
		return "", UserErr("Give the assistant a name, and a life of 1 to 365 days")
	}
	secret := "rp_" + NewToken()
	return secret, a.tx(ctx, func(tx *sql.Tx) error {
		id, err := insert(ctx, tx, "INSERT INTO api_tokens(user_id,name,hash,created_at,expires_at) VALUES(?,?,?,?,?)",
			who.UserID, name, HashToken(secret), now(), time.Now().UTC().AddDate(0, 0, days).Format(stamp))
		if err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "token.create", fmt.Sprintf("token %d", id), fmt.Sprintf("%s, %d days", name, days))
	})
}

func (a *App) RevokeToken(ctx context.Context, who Actor, id int64) error {
	return a.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE api_tokens SET revoked_at=? WHERE id=? AND revoked_at='' AND (user_id=? OR ?)", now(), id, who.UserID, who.Admin())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return a.audit(ctx, tx, who, "token.revoke", fmt.Sprintf("token %d", id), "")
	})
}

// TokenActor turns a connector token into an actor, if AI is on and the token is live.
func (a *App) TokenActor(ctx context.Context, secret string) (Actor, error) {
	p, err := a.Policy(ctx)
	if err != nil {
		return Actor{}, err
	}
	if !p.On("ai_enabled") {
		return Actor{}, ErrForbidden
	}
	t, err := one[Token](ctx, a.DB, "SELECT * FROM api_tokens WHERE hash=?", HashToken(secret))
	if err != nil {
		return Actor{}, err
	}
	u, err := a.User(ctx, t.UserID)
	if err != nil {
		return Actor{}, err
	}
	if !t.Live() || u.Disabled {
		return Actor{}, ErrForbidden
	}
	if t.UsedAt < time.Now().UTC().Add(-time.Minute).Format(stamp) {
		if _, err := a.DB.ExecContext(ctx, "UPDATE api_tokens SET used_at=? WHERE id=?", now(), t.ID); err != nil {
			return Actor{}, err
		}
	}
	who := u.Actor(ViaMCP)
	who.Assistant = t.Name
	return who, nil
}
