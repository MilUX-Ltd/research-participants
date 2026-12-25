package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"
)

// ViaSchedule marks work the kit does on its own.
const ViaSchedule = "schedule"

const kitName = "the kit"

// Remind prepares a reminder for each booked session that is close enough, and
// emails it where the study's rules allow. Each booking is claimed before anything
// is sent, so a restart part way through can lose an email but never repeat one.
func (a *App) Remind(ctx context.Context) error {
	who := Actor{Name: kitName, Role: RoleAdmin, Via: ViaSchedule}
	soon, err := a.slots(ctx, `s.status='booked' AND s.reminded_at='' AND s.starts_at>? AND s.starts_at<=?
		AND s.study_id IN (SELECT id FROM studies WHERE status IN ('recruiting','fieldwork'))`, now(), hoursOn(control("reminder_hours").Max))
	if err != nil {
		return err
	}
	var problems []error
	for _, x := range soon {
		policy, err := a.StudyPolicy(ctx, x.StudyID)
		if err != nil {
			return err
		}
		if policy.Get("reminders") == Off || x.StartsAt > reminderEdge(policy) {
			continue
		}
		if err := a.remind(ctx, who, policy, x); err != nil {
			problems = append(problems, fmt.Errorf("session %d: %w", x.ID, err))
		}
	}
	return errors.Join(problems...)
}

// reminderEdge is the latest start time that is due a reminder now.
func reminderEdge(p Policy) string { return hoursOn(p.Int("reminder_hours")) }

func hoursOn(n int) string {
	return time.Now().UTC().Add(time.Duration(n) * time.Hour).Format(stamp)
}

func (a *App) remind(ctx context.Context, who Actor, policy Policy, x SlotView) error {
	p, err := a.Person(ctx, who, x.StudyID, x.Participant.Int64)
	if err != nil {
		return err
	}
	if contactable(p) != nil {
		return nil
	}
	t, err := one[Template](ctx, a.DB, "SELECT * FROM templates WHERE reminder=1 AND lang IN (?,'en') ORDER BY lang='en' LIMIT 1", p.Lang)
	if errors.Is(err, ErrNotFound) {
		return nil // Message wording says that none is set
	}
	if err != nil {
		return err
	}
	var id int64
	err = a.tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE slots SET reminded_at=? WHERE id=? AND reminded_at='' AND status='booked' AND participant_id=?", now(), x.ID, p.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil
		}
		id, err = a.addDraft(ctx, tx, who, x.StudyID, p.ID, t.Subject, t.Body, t.Lang)
		return err
	})
	if err != nil || id == 0 {
		return err
	}
	if policy.Get("reminders") != "send" || !policy.On("outbound_email") || a.Mailer == nil || p.Email == "" {
		return nil
	}
	return a.Send(ctx, who, x.StudyID, id, false)
}

// RunReminders looks for reminders now and every minute until ctx ends.
func (a *App) RunReminders(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		if err := a.Remind(ctx); err != nil && ctx.Err() == nil {
			log.Printf("reminders: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

type WaitingReminders struct {
	StudyID int64 `db:"study_id"`
	N       int64 `db:"n"`
}

// RemindersWaiting counts prepared or failed reminders, by study, for sessions still to come.
func (a *App) RemindersWaiting(ctx context.Context, who Actor) ([]WaitingReminders, error) {
	clause, args := studyClause(who)
	return all[WaitingReminders](ctx, a.DB, `SELECT m.study_id, count(*) AS n FROM messages m JOIN studies s ON s.id=m.study_id
		WHERE m.author=? AND m.status IN ('draft','failed') AND EXISTS (SELECT 1 FROM slots x WHERE x.study_id=m.study_id AND x.participant_id=m.participant_id AND x.status='booked' AND x.starts_at>?)
		AND `+clause+" GROUP BY m.study_id ORDER BY m.study_id", append([]any{kitName, now()}, args...)...)
}
