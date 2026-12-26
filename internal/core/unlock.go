package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// On a Mac, one account can be opened with Touch ID. The app asks macOS who is there,
// then runs the bundled program to make a link that signs that account in. The link
// gives away nothing new: whoever can run the program can read the data and its key.
const (
	unlockUserKey = "unlock_user"
	unlockLinkKey = "unlock_link"
)

// UnlockUser says whose account Touch ID opens. It is 0 when nobody has linked
// theirs, or an administrator has not allowed it.
func (a *App) UnlockUser(ctx context.Context) (int64, error) {
	p, err := a.Policy(ctx)
	if err != nil || !p.On("mac_unlock") {
		return 0, err
	}
	v, err := getSetting(ctx, a.DB, unlockUserKey)
	if errors.Is(err, ErrNotFound) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(v, 10, 64)
}

// SetUnlock links the person's own account to Touch ID, in place of any other, or
// unlinks it. Linking takes their password, in case they left the kit open.
func (a *App) SetUnlock(ctx context.Context, u User, on bool, password string) error {
	if on {
		p, err := a.Policy(ctx)
		if err != nil {
			return err
		}
		if !p.On("mac_unlock") {
			return ErrForbidden
		}
		if !CheckPassword(u.Password, password) {
			return UserErr("Your password is not right")
		}
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		action := "user.unlock_off"
		if on {
			action = "user.unlock_on"
			if err := setSetting(ctx, tx, unlockUserKey, strconv.FormatInt(u.ID, 10)); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key=?", unlockLinkKey); err != nil {
				return err
			}
		} else if err := forgetUnlock(ctx, tx, u.ID); err != nil {
			return err
		}
		return a.audit(ctx, tx, u.Actor(ViaWeb), action, fmt.Sprintf("user %d", u.ID), "")
	})
}

// forgetUnlock unlinks an account, if it is the one that is linked.
func forgetUnlock(ctx context.Context, tx *sql.Tx, id int64) error {
	v, err := getSetting(ctx, tx, unlockUserKey)
	if errors.Is(err, ErrNotFound) || err == nil && v != strconv.FormatInt(id, 10) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM settings WHERE key IN (?,?)", unlockUserKey, unlockLinkKey)
	return err
}

// UnlockLink makes a link that signs the linked account in once, within a minute.
func (a *App) UnlockLink(ctx context.Context) (string, error) {
	id, err := a.UnlockUser(ctx)
	if err != nil {
		return "", err
	}
	if id == 0 {
		return "", UserErr("nobody has linked their account, so sign in with your password")
	}
	token := NewToken()
	return "/login/unlock/" + token, a.tx(ctx, func(tx *sql.Tx) error {
		return setSetting(ctx, tx, unlockLinkKey, linkValue(token, time.Minute))
	})
}

// Unlock uses up a link and opens a session. As with a password, the caller must
// still ask for the second step when the controls or the person's account say so.
func (a *App) Unlock(ctx context.Context, link string) (string, error) {
	spent := UserErr("That did not work. Try again, or sign in with your password.")
	id, err := a.UnlockUser(ctx)
	if err != nil {
		return "", err
	}
	token := NewToken()
	err = a.tx(ctx, func(tx *sql.Tx) error {
		if err := checkLink(ctx, tx, unlockLinkKey, link); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM settings WHERE key=?", unlockLinkKey); err != nil {
			return err
		}
		u, err := one[User](ctx, tx, "SELECT * FROM users WHERE id=? AND disabled=0", id)
		if err != nil {
			return err
		}
		return a.openSession(ctx, tx, u, token, "signin.unlock", false)
	})
	if errors.Is(err, ErrNotFound) {
		return "", spent
	}
	return token, err
}
