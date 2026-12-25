package core

import (
	"context"
	"crypto/hmac"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

type AuditEntry struct {
	ID     int64  `db:"id"`
	At     string `db:"at"`
	Actor  string `db:"actor"`
	Via    string `db:"via"`
	Action string `db:"action"`
	Object string `db:"object"`
	Detail string `db:"detail"`
	Hash   string `db:"hash"`
}

func (a *App) auditHash(prev string, e AuditEntry) string {
	b, _ := json.Marshal([]any{prev, e.ID, e.At, e.Actor, e.Via, e.Action, e.Object, e.Detail})
	return hex.EncodeToString(mac(a.Keys.audit_, string(b)))
}

// audit appends one entry, chained to the last. Detail must never carry
// anything that identifies a participant: entries outlive an erasure.
func (a *App) audit(ctx context.Context, tx *sql.Tx, who Actor, action, object, detail string) error {
	last, err := one[AuditEntry](ctx, tx, "SELECT * FROM audit ORDER BY id DESC LIMIT 1")
	if err != nil && err != ErrNotFound {
		return err
	}
	e := AuditEntry{ID: last.ID + 1, At: now(), Actor: who.Label(), Via: who.Via, Action: action, Object: object, Detail: detail}
	_, err = tx.ExecContext(ctx, "INSERT INTO audit VALUES(?,?,?,?,?,?,?,?)", e.ID, e.At, e.Actor, e.Via, e.Action, e.Object, e.Detail, a.auditHash(last.Hash, e))
	return err
}

// Log records an event that changes nothing else, such as an export or a sign-in.
func (a *App) Log(ctx context.Context, who Actor, action, object, detail string) error {
	return a.tx(ctx, func(tx *sql.Tx) error { return a.audit(ctx, tx, who, action, object, detail) })
}

// VerifyAudit walks the chain and reports the first broken entry. Removing the
// newest entries cannot be seen from the log alone; compare the count with a backup.
func (a *App) VerifyAudit(ctx context.Context) (int, error) {
	entries, err := all[AuditEntry](ctx, a.DB, "SELECT * FROM audit ORDER BY id")
	if err != nil {
		return 0, err
	}
	prev := ""
	for i, e := range entries {
		if e.ID != int64(i+1) || !hmac.Equal([]byte(e.Hash), []byte(a.auditHash(prev, e))) {
			return i, fmt.Errorf("the audit log has been altered at or before entry %d", e.ID)
		}
		prev = e.Hash
	}
	return len(entries), nil
}

func (a *App) AuditPage(ctx context.Context, who Actor, before int64) ([]AuditEntry, error) {
	if !who.Admin() {
		return nil, ErrForbidden
	}
	if before <= 0 {
		before = 1 << 62
	}
	return all[AuditEntry](ctx, a.DB, "SELECT * FROM audit WHERE id < ? ORDER BY id DESC LIMIT 100", before)
}
