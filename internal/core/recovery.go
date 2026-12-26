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
	return "/login/new/" + token, a.tx(ctx, func(tx *sql.Tx) error {
		if err := setSetting(ctx, tx, recoveryKey, linkValue(token, 15*time.Minute)); err != nil {
			return err
		}
		return a.audit(ctx, tx, atTheComputer, "user.recovery_link", "", "")
	})
}

// linkValue is what is kept of a link that works once: a hash, and when it ends.
func linkValue(token string, lasts time.Duration) string {
	return HashToken(token) + " " + time.Now().UTC().Add(lasts).Format(stamp)
}

// checkLink says whether token is the live link kept under key.
func checkLink(ctx context.Context, q querier, key, token string) error {
	v, err := getSetting(ctx, q, key)
	if err != nil {
		return err
	}
	hash, ends, _ := strings.Cut(v, " ")
	if hash != HashToken(token) || ends <= now() {
		return ErrNotFound
	}
	return nil
}

// Recoverable lists the administrators a live link can set a password for. A
// researcher asks an administrator instead.
func (a *App) Recoverable(ctx context.Context, token string) ([]User, error) {
	if err := checkLink(ctx, a.DB, recoveryKey, token); err != nil {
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
		if err := checkLink(ctx, tx, recoveryKey, token); err != nil {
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
		if err := forgetUnlock(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key=?", recoveryKey); err != nil {
			return err
		}
		return a.audit(ctx, tx, atTheComputer, "user.recover", fmt.Sprintf("user %d", id), detail)
	})
	return u, err
}

func getSetting(ctx context.Context, q querier, key string) (string, error) {
	v, err := one[keyValue](ctx, q, "SELECT key, CAST(value AS TEXT) AS value FROM settings WHERE key=?", key)
	return v.Value, err
}

func setSetting(ctx context.Context, tx *sql.Tx, key, value string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}
