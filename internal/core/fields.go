package core

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Field is one of the organisation's own fields on a person's record. Values
// are kept with the person's name and contact details, and treated the same way.
type Field struct {
	ID      int64  `db:"id"`
	Label   string `db:"label"`
	Choices string `db:"choices"` // one on each line, or empty for free text
}

func (f Field) ChoiceList() []string { return lines(f.Choices) }

func (a *App) Fields(ctx context.Context) ([]Field, error) { return fields(ctx, a.DB) }

func fields(ctx context.Context, q querier) ([]Field, error) {
	return all[Field](ctx, q, "SELECT * FROM fields ORDER BY id")
}

func (a *App) AddField(ctx context.Context, who Actor, f Field) error {
	if !who.Admin() || who.Via == ViaMCP {
		return ErrForbidden
	}
	f.Label = clean(strings.ReplaceAll(f.Label, "\n", " "), 80)
	choices := lines(clean(f.Choices, 4000))
	if f.Label == "" {
		return UserErr("Give the field a name")
	}
	if len(choices) == 1 {
		return UserErr("Give at least two choices, one on each line, or none")
	}
	if name := columnName(f.Label); name == "reference" || slices.Contains(csvHeader, name) {
		return UserErr("The kit already has a field called " + f.Label)
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		old, err := fields(ctx, tx)
		if err != nil {
			return err
		}
		for _, x := range old {
			if columnName(x.Label) == columnName(f.Label) {
				return UserErr("There is already a field called " + x.Label)
			}
		}
		id, err := insert(ctx, tx, "INSERT INTO fields(label,choices) VALUES(?,?)", f.Label, strings.Join(choices, "\n"))
		if err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "field.create", fmt.Sprintf("field %d", id), "")
	})
}

// DeleteField removes a field and everything recorded in it.
func (a *App) DeleteField(ctx context.Context, who Actor, id int64, confirm string) error {
	if !who.Admin() || who.Via == ViaMCP {
		return ErrForbidden
	}
	f, err := one[Field](ctx, a.DB, "SELECT * FROM fields WHERE id=?", id)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(confirm), f.Label) {
		return UserErr("Type " + f.Label + " to confirm")
	}
	return a.erasing(ctx, func(tx *sql.Tx) error {
		list, err := all[Participant](ctx, tx, "SELECT "+participantColumns+" FROM participants p WHERE p.identity_enc IS NOT NULL")
		if err != nil {
			return err
		}
		n := 0
		for _, p := range list {
			if err := a.openIdentity(&p); err != nil {
				return err
			}
			if _, ok := p.Fields[f.Label]; !ok {
				continue
			}
			delete(p.Fields, f.Label)
			if _, err := tx.ExecContext(ctx, "UPDATE participants SET identity_enc=? WHERE id=?", a.sealIdentity(p.ID, p.Identity), p.ID); err != nil {
				return err
			}
			n++
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM fields WHERE id=?", id); err != nil {
			return err
		}
		return a.audit(ctx, tx, who, "field.delete", fmt.Sprintf("field %d", id), fmt.Sprintf("%d values", n))
	})
}

// checkFields keeps only fields that exist, and values that they allow.
func (a *App) checkFields(ctx context.Context, tx *sql.Tx, in *ParticipantInput) error {
	list, err := fields(ctx, tx)
	if err != nil {
		return err
	}
	out := map[string]string{}
	for _, f := range list {
		v := clean(in.Fields[f.Label], 2000)
		if v == "" {
			continue
		}
		if f.Choices != "" && !slices.Contains(f.ChoiceList(), v) {
			return UserErr(fmt.Sprintf("%s: choose from the list", f.Label))
		}
		out[f.Label] = v
	}
	in.Fields = out
	return nil
}

func (i Identity) fieldText() string {
	return strings.Join(slices.Collect(maps.Values(i.Fields)), "\n")
}
