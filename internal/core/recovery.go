package core

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
)

// Whoever can run a command against the data folder already holds the database and
// its key, so letting them choose a new password gives them nothing they lack.
var atTheComputer = Actor{Name: "someone at the computer that holds the data", Via: ViaCLI}

const recoveryKey = "recovery"

// NewPasswordLink makes a link that lets an administrator choose a new password. It
// lasts 15 minutes and works once. Making another ends the one before.
func (a *App) NewPasswordLink(ctx context.Context) (string, error) {
	if needs, err := a.NeedsSetup(ctx); err != nil || needs {
		if err == nil {
			err = UserErr("nobody has an account yet, so open the kit and set it up")
		}
		return "", err
	}
	token := NewToken()
	value := HashToken(token) + " " + time.Now().UTC().Add(15*time.Minute).Format(stamp)
	return "/login/new/" + token, a.tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", recoveryKey, value); err != nil {
			return err
		}
		return a.audit(ctx, tx, atTheComputer, "user.recovery_link", "", "")
	})
}

func (a *App) checkRecovery(ctx context.Context, q querier, token string) error {
	v, err := one[keyValue](ctx, q, "SELECT key, CAST(value AS TEXT) AS value FROM settings WHERE key=?", recoveryKey)
	if err != nil {
		return err
	}
	hash, ends, _ := strings.Cut(v.Value, " ")
	if hash != HashToken(token) || ends <= now() {
		return ErrNotFound
	}
	return nil
}

// Recoverable lists the administrators a live link can set a password for. A
// researcher asks an administrator instead.
func (a *App) Recoverable(ctx context.Context, token string) ([]User, error) {
	if err := a.checkRecovery(ctx, a.DB, token); err != nil {
		return nil, err
	}
	return all[User](ctx, a.DB, "SELECT * FROM users WHERE role=? AND disabled=0 ORDER BY name", RoleAdmin)
}

// Recover sets the password, unlocks the account and uses up the link. The second
// step stays as it was unless the person says they have lost that as well.
func (a *App) Recover(ctx context.Context, token string, id int64, password string, lostSecond bool) (User, error) {
	if err := checkNewPassword(password); err != nil {
		return User{}, err
	}
	var u User
	err := a.tx(ctx, func(tx *sql.Tx) error {
		if err := a.checkRecovery(ctx, tx, token); err != nil {
			return err
		}
		var err error
		if u, err = one[User](ctx, tx, "SELECT * FROM users WHERE id=? AND role=? AND disabled=0", id, RoleAdmin); err != nil {
			return UserErr("Choose whose password to set")
		}
		detail := "new password"
		if lostSecond {
			detail = "new password, and second step removed"
			if _, err := tx.ExecContext(ctx, "UPDATE users SET totp_on=0, totp_enc=NULL WHERE id=?", id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "UPDATE users SET password=?, failures=0, locked_until='' WHERE id=?", HashPassword(password), id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE api_tokens SET revoked_at=? WHERE user_id=? AND revoked_at=''", now(), id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM web_sessions WHERE user_id=?", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key=?", recoveryKey); err != nil {
			return err
		}
		return a.audit(ctx, tx, atTheComputer, "user.recover", fmt.Sprintf("user %d", id), detail)
	})
	return u, err
}
