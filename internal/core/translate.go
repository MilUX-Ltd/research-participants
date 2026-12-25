package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// Text is one piece of wording that participants read.
type Text struct{ Where, Source string }

// Part is the wording of one page. The page is offered in another language
// only when all of it has been translated.
type Part struct {
	Name  string
	Texts []Text
}

// Wording is everything participants read for one study or panel.
type Wording struct {
	Owner string // S-001 or panel 1
	Title string
	Parts []Part
}

func part(name string, texts ...Text) Part {
	p := Part{Name: name}
	for _, t := range texts {
		if t.Source != "" {
			p.Texts = append(p.Texts, t)
		}
	}
	return p
}

func questionTexts(qs []Question) []Text {
	var out []Text
	for i, q := range qs {
		out = append(out, Text{fmt.Sprintf("Question %d", i+1), q.Label})
		for j, o := range q.OptionList() {
			out = append(out, Text{fmt.Sprintf("Question %d, choice %d", i+1, j+1), o})
		}
	}
	return out
}

func ScreenerPart(s Study, qs []Question) Part {
	return part("Screener", append([]Text{{"Title", s.Title}, {"Purpose", s.Purpose}}, questionTexts(qs)...)...)
}

// ConsentPart covers a participant's own page. A study may have no form yet.
func ConsentPart(s Study, forms []ConsentForm) Part {
	texts := []Text{{"Title", s.Title}, {"Purpose", s.Purpose}}
	if len(forms) > 0 {
		texts = append(texts, Text{"Consent form title", forms[0].Title}, Text{"Information about the research", forms[0].Info})
		for i, st := range forms[0].Statements() {
			texts = append(texts, Text{fmt.Sprintf("Consent statement %d", i+1), st.Text})
		}
	}
	return part("Their own page", texts...)
}

func SurveyPart(v Survey, qs []Question) Part {
	return part("Survey: "+v.Title, append([]Text{{"Survey title", v.Title}, {"Survey introduction", v.Intro}}, questionTexts(qs)...)...)
}

func PanelPart(x Panel, qs []Question) Part {
	return part("Sign-up page", append([]Text{{"Name", x.Name}, {"Description", x.Description}, {"How details are used", x.Privacy}}, questionTexts(qs)...)...)
}

func PanelOwner(id int64) string { return fmt.Sprintf("panel %d", id) }

func (a *App) StudyWording(ctx context.Context, who Actor, id int64) (Wording, error) {
	s, err := a.Study(ctx, who, id)
	if err != nil {
		return Wording{}, err
	}
	w := Wording{Owner: s.Ref(), Title: s.Title}
	qs, err := a.Questions(ctx, id)
	if err != nil {
		return w, err
	}
	forms, err := a.ConsentForms(ctx, id)
	if err != nil {
		return w, err
	}
	w.Parts = []Part{ScreenerPart(s, qs), ConsentPart(s, forms)}
	surveys, err := a.Surveys(ctx, who, id)
	if err != nil {
		return w, err
	}
	for _, v := range surveys {
		if qs, err = a.SurveyQuestions(ctx, v.ID); err != nil {
			return w, err
		}
		w.Parts = append(w.Parts, SurveyPart(v, qs))
	}
	return w, nil
}

func (a *App) PanelWording(ctx context.Context, who Actor, id int64) (Wording, error) {
	if err := a.panelAccess(ctx, who, true); err != nil {
		return Wording{}, err
	}
	x, _, err := a.Panel(ctx, who, id)
	if err != nil {
		return Wording{}, err
	}
	qs, err := a.PanelQuestions(ctx, id)
	return Wording{Owner: PanelOwner(id), Title: x.Name, Parts: []Part{PanelPart(x, qs)}}, err
}

// Translated returns what has been translated for an owner, by English text.
func (a *App) Translated(ctx context.Context, owner, lang string) (map[string]string, error) {
	list, err := all[struct {
		Source string `db:"source"`
		Text   string `db:"text"`
	}](ctx, a.DB, "SELECT source, text FROM translations WHERE owner=? AND lang=?", owner, lang)
	out := map[string]string{}
	for _, t := range list {
		out[t.Source] = t.Text
	}
	return out, err
}

// Missing counts the texts of a part that have no translation.
func (p Part) Missing(have map[string]string) int {
	n := 0
	for _, t := range p.Texts {
		if have[t.Source] == "" {
			n++
		}
	}
	return n
}

// Offered returns the translations of every language a page can be shown in.
func (a *App) Offered(ctx context.Context, owner string, page Part) (map[string]map[string]string, error) {
	out := map[string]map[string]string{}
	for _, l := range a.Langs.Others() {
		have, err := a.Translated(ctx, owner, l.Code)
		if err != nil {
			return nil, err
		}
		if page.Missing(have) == 0 {
			out[l.Code] = have
		}
	}
	return out, nil
}

// SaveTranslations keeps translations of the wording in w, which the caller got
// from StudyWording or PanelWording and so may change. An empty text removes one.
func (a *App) SaveTranslations(ctx context.Context, who Actor, w Wording, lang string, texts map[string]string) error {
	if who.Via == ViaMCP || w.Owner == "" {
		return ErrForbidden
	}
	if a.Langs.Get(lang).Code != lang || lang == "en" {
		return ErrNotFound
	}
	known := map[string]bool{}
	for _, p := range w.Parts {
		for _, t := range p.Texts {
			known[t.Source] = true
		}
	}
	return a.tx(ctx, func(tx *sql.Tx) error {
		n := 0
		for source, text := range texts {
			source, text = clean(source, 20000), clean(text, 40000)
			if !known[source] {
				continue
			}
			var err error
			if text == "" {
				_, err = tx.ExecContext(ctx, "DELETE FROM translations WHERE owner=? AND lang=? AND source=?", w.Owner, lang, source)
			} else {
				n++
				_, err = tx.ExecContext(ctx, "INSERT INTO translations(owner,lang,source,text) VALUES(?,?,?,?) ON CONFLICT DO UPDATE SET text=excluded.text", w.Owner, lang, source, text)
			}
			if err != nil {
				return err
			}
		}
		return a.audit(ctx, tx, who, "translation.save", w.Owner, fmt.Sprintf("%s, %d texts", lang, n))
	})
}

// shownWords records a consent form as someone read it in another language.
func shownWords(f ConsentForm, words map[string]string) string {
	var sts []string
	for _, st := range f.Statements() {
		sts = append(sts, words[st.Text])
	}
	b, _ := json.Marshal(map[string]any{"title": words[f.Title], "information": words[f.Info], "statements": sts})
	return string(b)
}
