package core

import (
	"context"
	"database/sql"
	"maps"
	"slices"
)

type keyValue struct {
	Key   string `db:"key"`
	Value string `db:"value"`
}

// StudyRules returns what has been set for one study, for the page that changes it.
func (a *App) StudyRules(ctx context.Context, studyID int64) (Policy, error) {
	rows, err := all[keyValue](ctx, a.DB, "SELECT key, value FROM study_rules WHERE study_id=?", studyID)
	p := Policy{}
	for _, r := range rows {
		p[r.Key] = r.Value
	}
	return p, err
}

// recordControls are about someone's own record, which every study shares.
var recordControls = []string{"ai_read_profile", "ai_read_contact", "ai_read_notes"}

// StudyPolicy returns the controls in force in one study: its own rules, with the
// kit's for everything else. A study cannot open up more of someone's record than
// the rules for people outside studies allow.
func (a *App) StudyPolicy(ctx context.Context, studyID int64) (Policy, error) {
	kit, err := a.Policy(ctx)
	if err != nil {
		return nil, err
	}
	own, err := a.StudyRules(ctx, studyID)
	if err != nil {
		return nil, err
	}
	p := maps.Clone(kit)
	for _, c := range Controls {
		if c.Where&InStudy != 0 {
			p[c.Key] = own.Get(c.Key)
		}
	}
	for _, k := range recordControls {
		if !kit.On(k) {
			p[k] = Off
		}
	}
	return p, nil
}

// Started says whether the kit holds any studies, and anyone to ask.
func (a *App) Started(ctx context.Context) (studies, people bool, err error) {
	s, err := count(ctx, a.DB, "SELECT count(*) AS n FROM studies")
	if err != nil {
		return false, false, err
	}
	p, err := count(ctx, a.DB, "SELECT count(*) AS n FROM participants")
	return s > 0, p > 0, err
}

// StudyLevels lists how strict someone may make a new study, strictest first.
func (a *App) StudyLevels(ctx context.Context, who Actor) ([]Preset, error) {
	if who.Admin() {
		return Presets, nil
	}
	p, err := a.Policy(ctx)
	if err != nil {
		return nil, err
	}
	return Presets[:presetIndex(p.Get("researcher_study_rules"))+1], nil
}

// startRules checks the level someone chose for a new study. No choice means the strictest.
func (a *App) startRules(ctx context.Context, who Actor, level string) (Policy, error) {
	if level == "" {
		level = Presets[0].Key
	}
	rules := PresetPolicy(level, InStudy)
	if rules == nil {
		return nil, UserErr("Choose how strict the study should be")
	}
	allowed, err := a.StudyLevels(ctx, who)
	if err == nil && !slices.ContainsFunc(allowed, func(p Preset) bool { return p.Key == level }) {
		err = ErrForbidden
	}
	return rules, err
}

func saveRules(ctx context.Context, tx *sql.Tx, studyID int64, rules Policy) error {
	for k, v := range rules {
		if _, err := tx.ExecContext(ctx, "INSERT INTO study_rules(study_id,key,value) VALUES(?,?,?) ON CONFLICT DO UPDATE SET value=excluded.value", studyID, k, v); err != nil {
			return err
		}
	}
	return nil
}

// SetStudyRules changes some of a study's rules and records each change. Only an
// administrator can, so that a team cannot relax its own study.
func (a *App) SetStudyRules(ctx context.Context, who Actor, studyID int64, changes Policy) error {
	if !who.Admin() || who.Via == ViaMCP {
		return ErrForbidden
	}
	s, err := a.Study(ctx, who, studyID)
	if err != nil {
		return err
	}
	if err := checkChanges(changes, InStudy); err != nil {
		return err
	}
	old, err := a.StudyRules(ctx, studyID)
	if err != nil {
		return err
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		if err := saveRules(ctx, tx, studyID, changes); err != nil {
			return err
		}
		for _, c := range Controls {
			if v, ok := changes[c.Key]; ok && v != old.Get(c.Key) {
				if err := a.audit(ctx, tx, who, "study.rule", s.Ref(), c.Key+": "+old.Get(c.Key)+" to "+v); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// copyRules gives a copied study the rules of the original. An administrator may
// have relaxed that one by hand, so a researcher's copy is held to what they could
// have chosen: any looser control goes back to the loosest level open to them.
func (a *App) copyRules(ctx context.Context, who Actor, studyID int64) (Policy, error) {
	rules, err := a.StudyRules(ctx, studyID)
	if err != nil || who.Admin() {
		return rules, err
	}
	levels, err := a.StudyLevels(ctx, who)
	if err != nil {
		return nil, err
	}
	limit := PresetPolicy(levels[len(levels)-1].Key, InStudy)
	for k, v := range limit {
		if control(k).looser(rules.Get(k), v) {
			rules[k] = v
		}
	}
	return rules, nil
}
