package core

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"time"

	"github.com/milux-ltd/research-participants/internal/update"
)

// mayUpdate allows an administrator, in person, in a copy that can update itself.
func (a *App) mayUpdate(who Actor) error {
	if !who.Admin() || who.Via == ViaMCP {
		return ErrForbidden
	}
	if a.Updater == nil {
		return ErrNotFound
	}
	return nil
}

func (a *App) updatesOn(ctx context.Context) error {
	p, err := a.Policy(ctx)
	if err == nil && !p.On("update_checks") {
		err = UserErr("Looking for new versions is switched off in Data and AI controls")
	}
	return err
}

func plainProblem(err error) error {
	var p update.Problem
	if errors.As(err, &p) {
		return UserErr(p)
	}
	return err
}

// UpdateStatus says what is known about new versions, without asking anyone.
func (a *App) UpdateStatus(who Actor) (update.Status, error) {
	if err := a.mayUpdate(who); err != nil {
		return update.Status{}, err
	}
	return a.Updater.Status(), nil
}

// LookForUpdate asks GitHub for the newest version now.
func (a *App) LookForUpdate(ctx context.Context, who Actor) error {
	if err := a.mayUpdate(who); err != nil {
		return err
	}
	if err := a.updatesOn(ctx); err != nil {
		return err
	}
	return plainProblem(a.Updater.Look(ctx))
}

// InstallUpdate starts installing the version the administrator was shown.
func (a *App) InstallUpdate(ctx context.Context, who Actor, version string) error {
	if err := a.mayUpdate(who); err != nil {
		return err
	}
	if err := a.updatesOn(ctx); err != nil {
		return err
	}
	// The entry is kept only if the update starts.
	return a.tx(ctx, func(tx *sql.Tx) error {
		if err := a.audit(ctx, tx, who, "kit.update", "", a.Updater.Status().Current+" to "+version); err != nil {
			return err
		}
		return plainProblem(a.Updater.Install(version))
	})
}

// RunUpdates looks for a new version once a day while the control is on.
func (a *App) RunUpdates(ctx context.Context) {
	if a.Updater == nil {
		return
	}
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	for {
		// Someone may have turned the control on or off since the last look.
		if a.updatesOn(ctx) == nil && time.Since(a.Updater.Status().Checked) > 24*time.Hour {
			if err := a.Updater.Look(ctx); err != nil && ctx.Err() == nil {
				log.Printf("updates: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
