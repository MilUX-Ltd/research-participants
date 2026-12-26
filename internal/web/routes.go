package web

import (
	"archive/zip"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/milux-ltd/research-participants/internal/core"
	"github.com/milux-ltd/research-participants/internal/lang"
)

type data = map[string]any

// same catches a slip in a password nobody can see being typed.
func same(c *ctx, name string) error {
	if c.form(name) != c.form("again") {
		return core.UserErr("The two passwords are not the same. Type them again.")
	}
	return nil
}

func (s *Server) routes(mux *http.ServeMux) {
	a := s.App
	page := func(p string, fn pageFunc) { s.page(mux, p, false, fn) }
	action := func(p string, fn actionFunc, back pageFunc) { s.action(mux, p, false, fn, back) }
	public := func(p string, fn pageFunc) { s.page(mux, p, true, fn) }
	publicAction := func(p string, fn actionFunc, back pageFunc) { s.action(mux, p, true, fn, back) }

	// Setting up and signing in.
	setup := func(c *ctx) (string, string, data, error) {
		needs, err := a.NeedsSetup(c)
		if err == nil && !needs {
			http.Redirect(c.w, c.r, "/login", http.StatusSeeOther)
			return "", "", nil, nil
		}
		return "setup", "Set up", data{"NeedCode": s.SetupCode != ""}, err
	}
	public("/setup", setup)
	publicAction("/setup", func(c *ctx) (string, error) {
		if s.SetupCode != "" && c.form("code") != s.SetupCode {
			return "", core.UserErr("Enter the setup code. It is in this server's log.")
		}
		if err := same(c, "password"); err != nil {
			return "", err
		}
		if _, err := a.Setup(c, c.form("name"), c.form("email"), c.form("password")); err != nil {
			return "", err
		}
		token, err := a.SignIn(c, c.form("email"), c.form("password"))
		if err != nil {
			return "", err
		}
		s.setCookie(c, token)
		return "/", nil
	}, setup)
	login := func(c *ctx) (string, string, data, error) {
		if needs, err := a.NeedsSetup(c); err != nil || needs {
			http.Redirect(c.w, c.r, "/setup", http.StatusSeeOther)
			return "", "", nil, err
		}
		d := data{}
		if a.SSO != nil {
			d["SSO"] = a.SSO.Name
		}
		if s.MacApp {
			id, err := a.UnlockUser(c)
			if err != nil {
				return "", "", nil, err
			}
			d["Unlock"] = id != 0
		}
		return "login", "Sign in", d, nil
	}
	public("/login", login)
	publicAction("/login", func(c *ctx) (string, error) {
		token, err := a.SignIn(c, c.form("email"), c.form("password"))
		if err != nil {
			return "", err
		}
		s.setCookie(c, token)
		return "/", nil
	}, login)
	public("/login/forgotten", func(c *ctx) (string, string, data, error) {
		return "forgotten", "Forgotten your password?", data{"MacApp": s.MacApp}, nil
	})
	// The link comes from someone at the computer that holds the data.
	newPassword := func(c *ctx) (string, string, data, error) {
		list, err := a.Recoverable(c, c.r.PathValue("token"))
		second := false
		for _, u := range list {
			second = second || u.TOTPOn
		}
		return "new_password", "Choose a new password", data{"List": list, "Second": second}, err
	}
	public("/login/new/{token}", newPassword)
	publicAction("/login/new/{token}", func(c *ctx) (string, error) {
		if err := same(c, "password"); err != nil {
			return "", err
		}
		u, err := a.Recover(c, c.r.PathValue("token"), int64(c.num("user")), c.form("password"), c.form("second") == "lost")
		if err != nil {
			return "", err
		}
		token, err := a.SignIn(c, u.Email, c.form("password"))
		if err != nil {
			return "", err
		}
		s.setCookie(c, token)
		return "/", nil
	}, newPassword)
	const tripCookie = "participants_sso"
	trip := func(c *ctx, value string, age int) {
		http.SetCookie(c.w, &http.Cookie{Name: tripCookie, Value: value, Path: "/login/sso", MaxAge: age, HttpOnly: true,
			Secure: strings.HasPrefix(a.URL, "https://"), SameSite: http.SameSiteLaxMode})
	}
	// These are plain visits, so they show the sign-in page again when something is wrong.
	visit := func(path string, fn func(*ctx) (string, error)) {
		public(path, func(c *ctx) (string, string, data, error) {
			if !s.limits.allow("visit " + s.clientIP(c.r)) {
				return "", "", nil, core.UserErr("Too many attempts. Wait a minute and try again.")
			}
			next, err := fn(c)
			var ue core.UserErr
			if errors.As(err, &ue) {
				name, title, d, err := login(c)
				if err == nil && name != "" {
					s.render(c, http.StatusUnprocessableEntity, name, title, d, ue.Error())
				}
				return "", "", nil, err
			}
			if err == nil {
				http.Redirect(c.w, c.r, next, http.StatusSeeOther)
			}
			return "", "", nil, err
		})
	}
	visit("/login/unlock/{token}", func(c *ctx) (string, error) {
		token, err := a.Unlock(c, c.r.PathValue("token"))
		if err == nil {
			s.setCookie(c, token)
		}
		return "/", err
	})
	visit("/login/sso", func(c *ctx) (string, error) {
		to, note, err := a.StartSSO(c)
		if err == nil {
			trip(c, note, 600)
		}
		return to, err
	})
	visit("/login/sso/callback", func(c *ctx) (string, error) {
		note := ""
		if k, err := c.r.Cookie(tripCookie); err == nil {
			note = k.Value
		}
		trip(c, "", -1)
		q := c.r.URL.Query()
		token, err := a.FinishSSO(c, note, q.Get("state"), q.Get("code"))
		if err == nil {
			s.setCookie(c, token)
		}
		return "/", err
	})
	code := func(c *ctx) (string, string, data, error) {
		d := data{"First": !c.user.TOTPOn, "Plain": true}
		if !c.user.TOTPOn {
			secret, err := a.StartMFA(c, c.user)
			if err != nil {
				return "", "", nil, err
			}
			d["Secret"] = secret
			d["URI"] = "otpauth://totp/" + url.PathEscape("Research Participants:"+c.user.Email) + "?secret=" + secret + "&issuer=" + url.PathEscape("Research Participants")
		}
		return "code", "Second sign-in step", d, nil
	}
	page("/login/code", code)
	action("/login/code", func(c *ctx) (string, error) {
		if !s.limits.allow(fmt.Sprintf("code %d", c.user.ID)) {
			return "", core.UserErr("Too many attempts. Wait a minute and try again.")
		}
		return "/", a.FinishMFA(c, c.user, c.token, c.form("code"))
	}, code)
	action("/logout", func(c *ctx) (string, error) {
		s.setCookie(c, "")
		return "/login", a.SignOut(c, c.token)
	}, nil)

	// Front page.
	page("/{$}", func(c *ctx) (string, string, data, error) {
		studies, err := a.Studies(c, c.who)
		if err != nil {
			return "", "", nil, err
		}
		sessions, err := a.UpcomingSlots(c, c.who)
		if err != nil {
			return "", "", nil, err
		}
		d := data{"Studies": studies, "Sessions": sessions, "Due": 0}
		if c.who.Admin() {
			people, old, err := a.Due(c, c.who)
			if err != nil {
				return "", "", nil, err
			}
			d["Due"] = len(people) + len(old)
			if d["Requests"], err = a.Requests(c, c.who, true); err != nil {
				return "", "", nil, err
			}
		}
		files, err := a.FilesDue(c, c.who)
		if err != nil {
			return "", "", nil, err
		}
		d["Files"] = len(files)
		if d["Reminders"], err = a.RemindersWaiting(c, c.who); err != nil {
			return "", "", nil, err
		}
		if d["Panels"], err = a.PanelsWaiting(c, c.who); err != nil {
			return "", "", nil, err
		}
		if c.who.Admin() {
			studies, people, err := a.Started(c)
			if err != nil {
				return "", "", nil, err
			}
			if a.Updater != nil {
				if d["Update"], err = a.UpdateStatus(c.who); err != nil {
					return "", "", nil, err
				}
			}
			d["HasStudies"], d["HasPeople"], d["GetStarted"] = studies, people, !studies || !people
			d["Dir"], d["KeyFile"], d["KeyInside"] = a.Dir, a.KeyFile, filepath.Dir(a.KeyFile) == a.Dir
		}
		return "home", "Home", d, nil
	})

	s.participantRoutes(page, action)
	s.studyRoutes(page, action)
	s.settingsRoutes(page, action)
	s.recordRoutes(page, action)
	s.publicRoutes(public, publicAction)
}

func identity(c *ctx) core.ParticipantInput {
	return core.ParticipantInput{
		Identity: core.Identity{Name: c.form("name"), Email: c.form("email"), Phone: c.form("phone"), AccessNeeds: c.form("access_needs"), Notes: c.form("notes")},
		Role:     c.form("role"), Affiliation: c.form("affiliation"), Region: c.form("region"), Tags: c.form("tags"), AIOk: c.form("ai_ok"),
	}
}

// details reads a person's record from a staff form, with the organisation's own fields.
func (s *Server) details(c *ctx) (core.ParticipantInput, error) {
	in := identity(c)
	own, err := s.App.Fields(c)
	in.Fields = map[string]string{}
	for _, f := range own {
		in.Fields[f.Label] = c.form(fmt.Sprintf("f%d", f.ID))
	}
	return in, err
}

func question(c *ctx) core.Question {
	return core.Question{Label: c.form("label"), Kind: c.form("kind"), Options: c.form("options"), Accept: c.form("accept"),
		Required: c.form("required") == "on", Sensitive: c.form("sensitive") == "on"}
}

func (s *Server) participantRoutes(page func(string, pageFunc), action func(string, actionFunc, pageFunc)) {
	a := s.App
	at := func(id int64) string { return fmt.Sprintf("/participants/%d", id) }

	page("/participants", func(c *ctx) (string, string, data, error) {
		q, status := c.r.URL.Query().Get("q"), c.r.URL.Query().Get("status")
		list, err := a.Participants(c, c.who, q, status)
		return "participants", "People", data{"List": list, "Q": q, "Status": status, "CanAdd": c.who.Admin() || c.policy.On("researcher_all_participants") && c.policy.On("researcher_contact"),
			"CanExport": c.who.Admin() || c.policy.On("researcher_export") && c.policy.On("researcher_contact")}, err
	})
	newPage := func(c *ctx) (string, string, data, error) {
		own, err := a.Fields(c)
		return "participant_edit", "Add a person", data{"P": core.Participant{AIOk: "unasked"}, "New": true, "Fields": own}, err
	}
	page("/participants/new", newPage)
	action("/participants", func(c *ctx) (string, error) {
		in, err := s.details(c)
		if err != nil {
			return "", err
		}
		id, err := a.CreateParticipant(c, c.who, in)
		return at(id), err
	}, newPage)
	importPage := func(c *ctx) (string, string, data, error) {
		if !c.who.Admin() {
			return "", "", nil, core.ErrForbidden
		}
		return "import", "Import people", data{"Added": c.r.URL.Query().Get("added"), "Known": c.r.URL.Query().Get("known")}, nil
	}
	page("/participants/import", importPage)
	action("/participants/import", func(c *ctx) (string, error) {
		f, _, err := c.r.FormFile("file")
		if err != nil {
			return "", core.UserErr("Choose a CSV file")
		}
		defer f.Close()
		added, known, err := a.Import(c, c.who, f)
		return fmt.Sprintf("/participants/import?added=%d&known=%d", added, known), err
	}, importPage)
	page("/participants/export.csv", func(c *ctx) (string, string, data, error) {
		var b strings.Builder
		if err := a.ExportCSV(c, c.who, &b); err != nil {
			return "", "", nil, err
		}
		download(c, "text/csv; charset=utf-8", "participants.csv", b.String())
		return "", "", nil, nil
	})
	show := func(c *ctx) (string, string, data, error) {
		p, err := a.Participant(c, c.who, c.id("id"))
		if err != nil {
			return "", "", nil, err
		}
		studies, err := a.ParticipantStudies(c, c.who, p.ID)
		if err != nil {
			return "", "", nil, err
		}
		d := data{"P": p, "Studies": studies, "Hows": core.ContactHows, "Rights": core.RequestKinds, "Today": today(a)}
		if d["Contacts"], err = a.Contacts(c, c.who, p.ID); errors.Is(err, core.ErrForbidden) {
			d["NoContacts"], err = true, nil
		}
		if err != nil {
			return "", "", nil, err
		}
		if d["Fields"], err = a.Fields(c); err != nil {
			return "", "", nil, err
		}
		if c.who.Admin() {
			d["SignUps"], err = a.SignUps(c, c.who, p.ID)
		}
		return "participant", p.Ref(), d, err
	}
	page("/participants/{id}", show)
	edit := func(c *ctx) (string, string, data, error) {
		p, err := a.Participant(c, c.who, c.id("id"))
		if err != nil {
			return "", "", nil, err
		}
		own, err := a.Fields(c)
		return "participant_edit", "Change " + p.Ref(), data{"P": p, "Fields": own}, err
	}
	page("/participants/{id}/edit", edit)
	action("/participants/{id}/edit", func(c *ctx) (string, error) {
		in, err := s.details(c)
		if err != nil {
			return "", err
		}
		return at(c.id("id")) + "?done=saved", a.UpdateParticipant(c, c.who, c.id("id"), in)
	}, edit)
	action("/participants/{id}/status", func(c *ctx) (string, error) {
		return at(c.id("id")) + "?done=saved", a.SetParticipantStatus(c, c.who, c.id("id"), c.form("status"))
	}, show)
	action("/participants/{id}/contacts", func(c *ctx) (string, error) {
		return at(c.id("id")) + "?done=added", a.AddContact(c, c.who, c.id("id"), c.form("how"), c.form("on"), c.form("note"))
	}, show)
	action("/participants/{id}/requests", func(c *ctx) (string, error) {
		return at(c.id("id")) + "?done=requested", a.AddRequest(c, c.who, c.id("id"), c.form("kind"), c.form("received"))
	}, show)
	action("/participants/{id}/erase", func(c *ctx) (string, error) {
		return at(c.id("id")) + "?done=erased", a.Erase(c, c.who, c.id("id"), c.form("confirm"))
	}, show)
	page("/participants/{id}/export", func(c *ctx) (string, string, data, error) {
		x, err := a.Export(c, c.who, c.id("id"))
		if err != nil {
			return "", "", nil, err
		}
		b, err := json.MarshalIndent(x, "", "  ")
		if err != nil {
			return "", "", nil, err
		}
		download(c, "application/json", x.Reference+".json", string(b))
		return "", "", nil, nil
	})

	panels := func(c *ctx) (string, string, data, error) {
		list, err := a.Panels(c, c.who)
		return "panels", "Panels", data{"List": list}, err
	}
	page("/panels", panels)
	action("/panels", func(c *ctx) (string, error) {
		id, err := a.SavePanel(c, c.who, core.Panel{Name: c.form("name"), Description: c.form("description")})
		return fmt.Sprintf("/panels/%d", id), err
	}, panels)
	panel := func(c *ctx) (string, string, data, error) {
		x, members, err := a.Panel(c, c.who, c.id("id"))
		d := data{"X": x, "Members": members, "Link": a.URL + "/join/" + x.Token}
		if err == nil && c.who.Admin() {
			w, err := a.PanelWording(c, c.who, x.ID)
			if err != nil {
				return "", "", nil, err
			}
			d["W"], d["At"] = w, fmt.Sprintf("/panels/%d/languages", x.ID)
			if d["Rows"], err = s.progress(c, w); err != nil {
				return "", "", nil, err
			}
			if d["Undecided"], err = a.Undecided(c, c.who, x.ID); err != nil {
				return "", "", nil, err
			}
			if d["Questions"], err = a.PanelQuestions(c, x.ID); err != nil {
				return "", "", nil, err
			}
		}
		return "panel", x.Name, d, err
	}
	page("/panels/{id}", panel)
	action("/panels/{id}", func(c *ctx) (string, error) {
		_, err := a.SavePanel(c, c.who, core.Panel{ID: c.id("id"), Name: c.form("name"), Description: c.form("description"), Privacy: c.form("privacy"), Open: c.form("open") == "on", Approve: c.form("approve") == "on"})
		return fmt.Sprintf("/panels/%d?done=saved", c.id("id")), err
	}, panel)
	panelLanguage := func(c *ctx) (string, string, data, error) {
		w, err := a.PanelWording(c, c.who, c.id("id"))
		if err != nil {
			return "", "", nil, err
		}
		d := data{"ID": c.id("id")}
		return "panel_language", "Translate the sign-up page", d, s.translation(c, w, d)
	}
	page("/panels/{id}/languages/{code}", panelLanguage)
	action("/panels/{id}/languages/{code}", func(c *ctx) (string, error) {
		w, err := a.PanelWording(c, c.who, c.id("id"))
		if err != nil {
			return "", err
		}
		return c.r.URL.Path + "?done=saved", a.SaveTranslations(c, c.who, w, c.r.PathValue("code"), translated(c))
	}, panelLanguage)
	action("/panels/{id}/members", func(c *ctx) (string, error) {
		in := c.form("remove") == ""
		return fmt.Sprintf("/panels/%d?done=saved", c.id("id")), a.SetPanelMember(c, c.who, c.id("id"), c.form("participant"), in)
	}, panel)
	action("/panels/{id}/questions", func(c *ctx) (string, error) {
		next := fmt.Sprintf("/panels/%d", c.id("id"))
		if id := c.num("delete"); id > 0 {
			return next + "?done=removed", a.DeletePanelQuestion(c, c.who, c.id("id"), int64(id))
		}
		q := question(c)
		q.PanelID = c.id("id")
		return next + "?done=added", a.AddPanelQuestion(c, c.who, q)
	}, panel)
	action("/panels/{id}/decide", func(c *ctx) (string, error) {
		pids, err := refs(c.r.PostForm["who"])
		if err != nil {
			return "", err
		}
		do := c.form("do")
		if do != "approve" && do != "decline" {
			return "", core.UserErr("Choose approve or decline")
		}
		return fmt.Sprintf("/panels/%d?done=saved", c.id("id")), a.DecideSignUps(c, c.who, c.id("id"), pids, do == "approve")
	}, panel)

	news := func(c *ctx) (string, string, data, error) {
		list, err := a.PanelMessages(c, c.who, c.id("id"))
		if err != nil {
			return "", "", nil, err
		}
		x, _, err := a.Panel(c, c.who, c.id("id"))
		q := c.r.URL.Query()
		return "panel_messages", "Messages to " + x.Name, data{"X": x, "List": list, "Placeholders": strings.Join(core.PanelPlaceholders, ", "), "Made": q.Get("made"), "Left": q.Get("left"),
			"Drafts": slices.ContainsFunc(list, func(m core.PanelMessage) bool { return m.Status == "draft" || m.Status == "failed" })}, err
	}
	page("/panels/{id}/messages", news)
	action("/panels/{id}/messages", func(c *ctx) (string, error) {
		if c.form("do") == "delete" {
			return c.r.URL.Path + "?done=removed", a.DeletePanelDrafts(c, c.who, c.id("id"), 0)
		}
		made, left, err := a.DraftPanelMessage(c, c.who, c.id("id"), c.form("to"), c.form("subject"), c.form("body"))
		return fmt.Sprintf("%s?made=%d&left=%d", c.r.URL.Path, made, left), err
	}, news)
	page("/panels/{id}/messages/{msg}", func(c *ctx) (string, string, data, error) {
		m, err := a.ReadyPanelMessage(c, c.who, c.id("id"), c.id("msg"))
		return "panel_message", m.Subject, data{"M": m, "CanSend": c.policy.On("outbound_email") && a.Mailer != nil}, err
	})
	action("/panels/{id}/messages/{msg}", func(c *ctx) (string, error) {
		next := fmt.Sprintf("/panels/%d/messages", c.id("id"))
		switch c.form("do") {
		case "delete":
			return next + "?done=removed", a.DeletePanelDrafts(c, c.who, c.id("id"), max(c.id("msg"), 1))
		case "send", "sent_by_hand":
			return next + "?done=saved", a.SendPanelMessage(c, c.who, c.id("id"), c.id("msg"), c.form("do") == "sent_by_hand")
		}
		return "", core.UserErr("Choose what to do with the message")
	}, news)
}

// controlSection is one heading on a page of controls, with what each is set to.
type controlSection struct {
	Name     string
	Controls []controlValue
}

type controlValue struct {
	core.Control
	Value string
}

func controlSections(p core.Policy, where core.Where) []controlSection {
	var out []controlSection
	for _, name := range core.Groups {
		s := controlSection{Name: name}
		for _, x := range core.Controls {
			if x.Group == name && x.Where&where != 0 {
				s.Controls = append(s.Controls, controlValue{x, p.Get(x.Key)})
			}
		}
		if len(s.Controls) > 0 {
			out = append(out, s)
		}
	}
	return out
}

// controlsGiven reads the controls that a form sent.
func controlsGiven(c *ctx) core.Policy {
	p := core.Policy{}
	for _, x := range core.Controls {
		if c.r.PostForm.Has(x.Key) {
			p[x.Key] = strings.TrimSpace(c.form(x.Key))
		}
	}
	return p
}

func download(c *ctx, kind, name, body string) {
	c.w.Header().Set("Content-Type", kind)
	c.w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	c.w.Write([]byte(body))
}

func (s *Server) studyRoutes(page func(string, pageFunc), action func(string, actionFunc, pageFunc)) {
	a := s.App
	at := func(c *ctx, sub string) string { return fmt.Sprintf("/studies/%d%s", c.id("id"), sub) }
	// tab wraps the pages of one study, which share a heading and navigation.
	tab := func(name string, fill func(*ctx, core.Study, data) error) pageFunc {
		return func(c *ctx) (string, string, data, error) {
			st, err := a.Study(c, c.who, c.id("id"))
			if err != nil {
				return "", "", nil, err
			}
			// The study's own rules decide what its pages offer.
			if c.policy, err = a.StudyPolicy(c, st.ID); err != nil {
				return "", "", nil, err
			}
			d := data{"S": st, "Tab": name}
			if err := fill(c, st, d); err != nil {
				return "", "", nil, err
			}
			return "study_" + name, st.Title, d, nil
		}
	}

	page("/studies", func(c *ctx) (string, string, data, error) {
		list, err := a.Studies(c, c.who)
		return "studies", "Studies", data{"List": list}, err
	})
	newPage := func(c *ctx) (string, string, data, error) {
		levels, err := a.StudyLevels(c, c.who)
		return "study_new", "Start a study", data{"Levels": levels}, err
	}
	page("/studies/new", newPage)
	read := func(c *ctx) core.Study {
		return core.Study{ID: c.id("id"), Title: c.form("title"), Purpose: c.form("purpose"), Method: c.form("method"), Target: c.num("target"), Level: c.form("level"), Controller: c.form("controller"),
			LawfulBasis: c.form("lawful_basis"), EthicsStatus: c.form("ethics_status"), EthicsRef: c.form("ethics_ref"), Gatekeeper: c.form("gatekeeper")}
	}
	action("/studies", func(c *ctx) (string, error) {
		id, err := a.CreateStudy(c, c.who, read(c))
		return fmt.Sprintf("/studies/%d", id), err
	}, newPage)

	overview := tab("overview", func(c *ctx, st core.Study, d data) (err error) {
		steps, err := a.Steps(c, st)
		if err != nil {
			return err
		}
		d["Steps"], d["Ready"] = steps, !slices.ContainsFunc(steps, func(x core.Step) bool { return !x.Done && !x.Optional })
		d["Level"] = c.policy.PresetName(core.InStudy)
		d["Members"], d["Others"], err = a.Team(c, c.who, st.ID)
		return err
	})
	page("/studies/{id}", overview)
	edit := tab("edit", func(c *ctx, st core.Study, d data) error { d["Bases"] = core.LawfulBases(); return nil })
	page("/studies/{id}/edit", edit)
	action("/studies/{id}/edit", func(c *ctx) (string, error) {
		return at(c, "?done=saved"), a.UpdateStudy(c, c.who, read(c))
	}, edit)
	rules := tab("rules", func(c *ctx, st core.Study, d data) error {
		own, err := a.StudyRules(c, st.ID)
		d["Rules"] = controlSections(own, core.InStudy)
		d["Presets"], d["Current"], d["Mail"] = core.Presets, own.PresetName(core.InStudy), a.Mailer != nil
		return err
	})
	page("/studies/{id}/rules", rules)
	action("/studies/{id}/rules", func(c *ctx) (string, error) {
		p := core.PresetPolicy(c.form("level"), core.InStudy)
		if p == nil {
			return "", core.UserErr("Choose how strict the study should be")
		}
		return at(c, "/rules?done=saved"), a.SetStudyRules(c, c.who, c.id("id"), p)
	}, rules)
	action("/studies/{id}/rules/controls", func(c *ctx) (string, error) {
		return at(c, "/rules?done=saved"), a.SetStudyRules(c, c.who, c.id("id"), controlsGiven(c))
	}, rules)
	action("/studies/{id}/status", func(c *ctx) (string, error) {
		return at(c, "?done=saved"), a.SetStudyStatus(c, c.who, c.id("id"), c.form("status"))
	}, overview)
	action("/studies/{id}/ai", func(c *ctx) (string, error) {
		return at(c, "?done=saved"), a.SetStudyAI(c, c.who, c.id("id"), c.form("allowed") == "on")
	}, overview)
	action("/studies/{id}/team", func(c *ctx) (string, error) {
		return at(c, "?done=saved"), a.SetTeam(c, c.who, c.id("id"), int64(c.num("user")), c.form("remove") == "")
	}, overview)
	action("/studies/{id}/copy", func(c *ctx) (string, error) {
		id, err := a.CopyStudy(c, c.who, c.id("id"))
		return fmt.Sprintf("/studies/%d?done=copied", id), err
	}, overview)
	page("/studies/{id}/pack.zip", func(c *ctx) (string, string, data, error) {
		files, err := a.ResearchPack(c, c.who, core.StudyRef(c.id("id")))
		if err != nil {
			return "", "", nil, err
		}
		c.w.Header().Set("Content-Type", "application/zip")
		c.w.Header().Set("Content-Disposition", `attachment; filename="`+core.StudyRef(c.id("id"))+`-pack.zip"`)
		z := zip.NewWriter(c.w)
		for _, f := range files {
			w, err := z.Create(f.Path)
			if err != nil {
				return "", "", nil, err
			}
			w.Write([]byte(f.Body))
		}
		return "", "", nil, z.Close()
	})

	screener := tab("screener", func(c *ctx, st core.Study, d data) (err error) {
		d["Link"] = a.URL + "/screen/" + st.ScreenerToken
		d["Questions"], err = a.Questions(c, st.ID)
		return err
	})
	page("/studies/{id}/screener", screener)
	action("/studies/{id}/screener", func(c *ctx) (string, error) {
		if id := c.num("delete"); id > 0 {
			return at(c, "/screener?done=removed"), a.DeleteQuestion(c, c.who, c.id("id"), int64(id))
		}
		q := question(c)
		q.StudyID = c.id("id")
		return at(c, "/screener?done=added"), a.AddQuestion(c, c.who, q)
	}, screener)
	// The same form a visitor sees, for a researcher to fill in with someone.
	assisted := tab("assisted", func(c *ctx, st core.Study, d data) (err error) {
		d["Questions"], err = a.Questions(c, st.ID)
		d["Posted"] = c.r.PostForm
		return err
	})
	page("/studies/{id}/screener/fill", assisted)
	action("/studies/{id}/screener/fill", func(c *ctx) (string, error) {
		st, err := a.Study(c, c.who, c.id("id"))
		if err != nil {
			return "", err
		}
		return at(c, "/people?done=added"), a.Screen(c, c.who, st, application(c))
	}, assisted)

	surveys := tab("surveys", func(c *ctx, st core.Study, d data) (err error) {
		d["List"], err = a.Surveys(c, c.who, st.ID)
		return err
	})
	page("/studies/{id}/surveys", surveys)
	action("/studies/{id}/surveys", func(c *ctx) (string, error) {
		id, err := a.SaveSurvey(c, c.who, core.Survey{StudyID: c.id("id"), Title: c.form("title"), Intro: c.form("intro"), Repeats: c.form("repeats") == "on"})
		return at(c, fmt.Sprintf("/surveys/%d", id)), err
	}, surveys)
	survey := tab("survey", func(c *ctx, st core.Study, d data) error {
		d["Tab"] = "surveys"
		v, err := a.Survey(c, c.who, st.ID, c.id("survey"))
		if err != nil {
			return err
		}
		qs, err := a.SurveyQuestions(c, v.ID)
		if err != nil {
			return err
		}
		list, err := a.SurveyAnswers(c, c.who, st.ID, v.ID)
		d["V"], d["Questions"], d["List"], d["Tallies"] = v, qs, list, core.Tallies(qs, list)
		return err
	})
	page("/studies/{id}/surveys/{survey}", func(c *ctx) (string, string, data, error) {
		// A wildcard fills a whole step of the path, so the CSV file is picked out here.
		if n, ok := strings.CutSuffix(c.r.PathValue("survey"), ".csv"); ok {
			id, _ := strconv.ParseInt(n, 10, 64)
			body, err := a.SurveyCSV(c, c.who, c.id("id"), id)
			if err == nil {
				download(c, "text/csv; charset=utf-8", fmt.Sprintf("%s-survey-%d.csv", core.StudyRef(c.id("id")), id), body)
			}
			return "", "", nil, err
		}
		return survey(c)
	})
	surveyAt := func(c *ctx, q string) string { return at(c, fmt.Sprintf("/surveys/%d%s", c.id("survey"), q)) }
	action("/studies/{id}/surveys/{survey}", func(c *ctx) (string, error) {
		_, err := a.SaveSurvey(c, c.who, core.Survey{ID: c.id("survey"), StudyID: c.id("id"), Title: c.form("title"), Intro: c.form("intro"), Repeats: c.form("repeats") == "on"})
		return surveyAt(c, "?done=saved"), err
	}, survey)
	action("/studies/{id}/surveys/{survey}/status", func(c *ctx) (string, error) {
		return surveyAt(c, "?done=saved"), a.SetSurveyStatus(c, c.who, c.id("id"), c.id("survey"), c.form("status"))
	}, survey)
	action("/studies/{id}/surveys/{survey}/questions", func(c *ctx) (string, error) {
		if id := c.num("delete"); id > 0 {
			return surveyAt(c, "?done=removed"), a.DeleteQuestion(c, c.who, c.id("id"), int64(id))
		}
		return surveyAt(c, "?done=added"), a.AddQuestion(c, c.who, core.Question{StudyID: c.id("id"), SurveyID: sql.NullInt64{Int64: c.id("survey"), Valid: true}, Label: c.form("label"),
			Kind: c.form("kind"), Options: c.form("options"), Required: c.form("required") == "on", Sensitive: c.form("sensitive") == "on"})
	}, survey)
	fillSurvey := tab("survey_fill", func(c *ctx, st core.Study, d data) (err error) {
		d["Tab"], d["Posted"] = "surveys", c.r.PostForm
		if d["V"], err = a.Survey(c, c.who, st.ID, c.id("survey")); err != nil {
			return err
		}
		if d["Questions"], err = a.SurveyQuestions(c, c.id("survey")); err != nil {
			return err
		}
		people, err := a.People(c, c.who, st.ID)
		d["Who"] = slices.DeleteFunc(people, func(p core.Person) bool {
			return p.Consent != "given" || p.Stage == "withdrawn" || p.Status == "erased"
		})
		return err
	})
	page("/studies/{id}/surveys/{survey}/fill", fillSurvey)
	action("/studies/{id}/surveys/{survey}/fill", func(c *ctx) (string, error) {
		st, err := a.Study(c, c.who, c.id("id"))
		if err != nil {
			return "", err
		}
		pid, err := core.ParseRef("P", c.form("participant"))
		if err != nil {
			return "", err
		}
		p, err := a.Person(c, c.who, st.ID, pid)
		if err != nil {
			return "", err
		}
		return surveyAt(c, "?done=saved"), a.AnswerSurvey(c, c.who, st, p, c.id("survey"), answersGiven(c))
	}, fillSurvey)

	languages := tab("languages", func(c *ctx, st core.Study, d data) error {
		w, err := a.StudyWording(c, c.who, st.ID)
		if err != nil {
			return err
		}
		d["W"], d["At"] = w, at(c, "/languages")
		d["Rows"], err = s.progress(c, w)
		return err
	})
	page("/studies/{id}/languages", languages)
	language := tab("language", func(c *ctx, st core.Study, d data) error {
		d["Tab"] = "languages"
		w, err := a.StudyWording(c, c.who, st.ID)
		if err != nil {
			return err
		}
		return s.translation(c, w, d)
	})
	page("/studies/{id}/languages/{code}", language)
	action("/studies/{id}/languages/{code}", func(c *ctx) (string, error) {
		w, err := a.StudyWording(c, c.who, c.id("id"))
		if err != nil {
			return "", err
		}
		return c.r.URL.Path + "?done=saved", a.SaveTranslations(c, c.who, w, c.r.PathValue("code"), translated(c))
	}, language)

	consent := tab("consent", func(c *ctx, st core.Study, d data) (err error) {
		forms, err := a.ConsentForms(c, st.ID)
		if err != nil {
			return err
		}
		d["Forms"] = forms
		rows := []core.Statement{
			{Text: "I have read the information about this research and have had the chance to ask questions.", Kind: "required"},
			{Text: "I understand that taking part is voluntary and that I can stop at any time without giving a reason.", Kind: "required"},
			{Text: "I agree to take part in this research.", Kind: "required"},
			{Text: "I agree to the session being recorded.", Kind: "optional"},
			{Text: "I agree to AI tools being used to process what I say in this research.", Kind: "ai"},
			{Text: "You may contact me about future research.", Kind: "optional"},
		}
		if len(forms) > 0 {
			rows = forms[0].Statements()
		}
		d["Rows"] = append(rows, core.Statement{Kind: "optional"}, core.Statement{Kind: "optional"})
		d["Register"], err = a.Consents(c, c.who, st.ID)
		return err
	})
	page("/studies/{id}/consent", consent)
	action("/studies/{id}/consent", func(c *ctx) (string, error) {
		texts, kinds := c.r.PostForm["statement"], c.r.PostForm["kind"]
		var sts []core.Statement
		for i, t := range texts {
			if i < len(kinds) {
				sts = append(sts, core.Statement{Text: t, Kind: kinds[i]})
			}
		}
		return at(c, "/consent?done=saved"), a.PublishConsent(c, c.who, c.id("id"), c.form("title"), c.form("info"), sts)
	}, consent)

	people := tab("people", func(c *ctx, st core.Study, d data) error {
		list, err := a.People(c, c.who, st.ID)
		if err != nil {
			return err
		}
		here := map[int64]bool{}
		for _, p := range list {
			here[p.ID] = true
		}
		others, err := a.Participants(c, c.who, "", "active")
		d["People"], d["Stages"] = list, core.Stages
		d["Others"] = slices.DeleteFunc(others, func(p core.Participant) bool { return here[p.ID] })
		if err != nil {
			return err
		}
		d["Chosen"] = c.r.PostForm["who"]
		if q := c.r.URL.Query(); q.Has("added") {
			d["Added"], d["Left"] = c.r.URL.Query().Get("added"), q.Get("left")
		}
		if d["Panels"], err = a.Panels(c, c.who); errors.Is(err, core.ErrForbidden) {
			err = nil
		}
		return err
	})
	page("/studies/{id}/people", people)
	action("/studies/{id}/people", func(c *ctx) (string, error) {
		return at(c, "/people?done=added"), a.AddPerson(c, c.who, c.id("id"), c.form("participant"), c.form("anyway") == "on")
	}, people)
	action("/studies/{id}/panel", func(c *ctx) (string, error) {
		added, left, err := a.AddPanel(c, c.who, c.id("id"), int64(c.num("panel")))
		return at(c, fmt.Sprintf("/people?added=%d&left=%d", added, left)), err
	}, people)
	action("/studies/{id}/stage", func(c *ctx) (string, error) {
		pids, err := refs(c.r.PostForm["who"])
		if err != nil {
			return "", err
		}
		return at(c, "/people?done=saved"), a.SetStages(c, c.who, c.id("id"), pids, c.form("stage"))
	}, people)
	person := tab("person", func(c *ctx, st core.Study, d data) error {
		p, err := a.Person(c, c.who, st.ID, c.id("pid"))
		if err != nil {
			return err
		}
		d["P"], d["Stages"], d["Link"] = p, core.Stages, ""
		if p.Lang != "en" {
			d["Lang"] = a.Langs.Get(p.Lang).Name
		}
		if len(p.TokenEnc) > 0 && c.policy.On("public_forms") && p.Status != "erased" {
			if d["Link"], err = a.Link(c, c.who, st.ID, p.ID); err != nil {
				return err
			}
		}
		forms, err := a.ConsentForms(c, st.ID)
		if err != nil {
			return err
		}
		if len(forms) > 0 {
			d["Form"], d["Posted"] = forms[0], c.r.PostForm
			offered, err := a.Offered(c, st.Ref(), core.ConsentPart(st, forms))
			if err != nil {
				return err
			}
			var ls []*lang.Language
			for _, l := range a.Langs.Others() {
				if offered[l.Code] != nil {
					ls = append(ls, l)
				}
			}
			d["Offered"] = ls
		}
		return nil
	})
	at2 := func(c *ctx, q string) string { return at(c, fmt.Sprintf("/people/%d%s", c.id("pid"), q)) }
	page("/studies/{id}/people/{pid}", person)
	action("/studies/{id}/people/{pid}/link", func(c *ctx) (string, error) {
		_, err := a.Link(c, c.who, c.id("id"), c.id("pid"))
		return at2(c, ""), err
	}, person)
	action("/studies/{id}/people/{pid}/stage", func(c *ctx) (string, error) {
		return at2(c, "?done=saved"), a.SetStage(c, c.who, c.id("id"), c.id("pid"), c.form("stage"))
	}, person)
	action("/studies/{id}/people/{pid}/consent", func(c *ctx) (string, error) {
		st, err := a.Study(c, c.who, c.id("id"))
		if err != nil {
			return "", err
		}
		p, err := a.Person(c, c.who, st.ID, c.id("pid"))
		if err != nil {
			return "", err
		}
		method := c.form("method")
		if method != "in person" && method != "paper form" && method != "spoken" {
			return "", core.UserErr("Choose how consent was given")
		}
		return at2(c, "?done=saved"), a.Decide(c, c.who, st, p, c.num("version"), method, statementAnswers(c), c.form("signature"), c.form("lang"))
	}, person)
	action("/studies/{id}/people/{pid}/withdraw", func(c *ctx) (string, error) {
		if _, err := a.Person(c, c.who, c.id("id"), c.id("pid")); err != nil {
			return "", err
		}
		return at2(c, "?done=withdrawn"), a.Withdraw(c, c.who, c.id("id"), c.id("pid"))
	}, person)

	sessions := tab("sessions", func(c *ctx, st core.Study, d data) (err error) {
		if d["Slots"], err = a.Slots(c, c.who, st.ID); err != nil {
			return err
		}
		d["People"], err = a.People(c, c.who, st.ID)
		d["Zone"], d["Mail"] = a.Zone.String(), a.Mailer != nil
		return err
	})
	page("/studies/{id}/sessions", sessions)
	action("/studies/{id}/sessions", func(c *ctx) (string, error) {
		return at(c, "/sessions?done=added"), a.AddSlot(c, c.who, c.id("id"), c.form("starts"), c.num("minutes"), c.form("location"))
	}, sessions)
	action("/studies/{id}/sessions/{slot}", func(c *ctx) (string, error) {
		next := at(c, "/sessions?done=saved")
		if ref := c.form("participant"); ref != "" {
			pid, err := core.ParseRef("P", ref)
			if err != nil {
				return "", err
			}
			p, err := a.Person(c, c.who, c.id("id"), pid)
			if err != nil {
				return "", core.UserErr("Choose someone who is in this study")
			}
			return next, a.Book(c, c.who, p, c.id("slot"))
		}
		return next, a.SetSlot(c, c.who, c.id("id"), c.id("slot"), c.form("status"))
	}, sessions)

	incentives := tab("incentives", func(c *ctx, st core.Study, d data) (err error) {
		if d["List"], err = a.Incentives(c, c.who, st.ID); err != nil {
			return err
		}
		d["People"], err = a.People(c, c.who, st.ID)
		return err
	})
	page("/studies/{id}/incentives", incentives)
	action("/studies/{id}/incentives", func(c *ctx) (string, error) {
		pid, err := core.ParseRef("P", c.form("participant"))
		if err != nil {
			return "", err
		}
		return at(c, "/incentives?done=added"), a.AddIncentive(c, c.who, c.id("id"), pid, c.form("amount"), c.form("kind"))
	}, incentives)
	action("/studies/{id}/incentives/{inc}", func(c *ctx) (string, error) {
		return at(c, "/incentives?done=saved"), a.SetIncentive(c, c.who, c.id("id"), c.id("inc"), c.form("status"), c.form("reference"))
	}, incentives)

	messages := tab("messages", func(c *ctx, st core.Study, d data) (err error) {
		if d["List"], err = a.Messages(c, c.who, st.ID); err != nil {
			return err
		}
		d["People"], err = a.People(c, c.who, st.ID)
		d["Placeholders"] = strings.Join(core.Placeholders, ", ")
		if err != nil {
			return err
		}
		d["Chosen"] = c.r.PostForm["to"]
		if d["Templates"], err = a.Templates(c); err != nil {
			return err
		}
		d["Template"] = core.Template{Lang: "en"}
		if id, _ := strconv.ParseInt(c.r.URL.Query().Get("template"), 10, 64); id > 0 {
			d["Template"], err = a.Template(c, id)
		}
		return err
	})
	page("/studies/{id}/messages", messages)
	action("/studies/{id}/messages", func(c *ctx) (string, error) {
		pids, err := refs(c.r.PostForm["to"])
		if err != nil {
			return "", err
		}
		return at(c, "/messages?done=saved"), a.DraftMessage(c, c.who, c.id("id"), pids, c.form("subject"), c.form("body"), c.form("lang"))
	}, messages)
	message := tab("message", func(c *ctx, st core.Study, d data) error {
		m, err := a.Render(c, c.who, st.ID, c.id("msg"))
		d["M"], d["CanSend"] = m, c.policy.On("outbound_email") && a.Mailer != nil
		return err
	})
	page("/studies/{id}/messages/{msg}", message)
	action("/studies/{id}/messages/{msg}", func(c *ctx) (string, error) {
		switch c.form("do") {
		case "delete":
			return at(c, "/messages?done=removed"), a.DeleteDraft(c, c.who, c.id("id"), c.id("msg"))
		case "send", "sent_by_hand":
			return at(c, "/messages?done=saved"), a.Send(c, c.who, c.id("id"), c.id("msg"), c.form("do") == "sent_by_hand")
		}
		return "", core.UserErr("Choose what to do with the message")
	}, messages)
	files := tab("files", func(c *ctx, st core.Study, d data) (err error) {
		if d["List"], err = a.Files(c, c.who, st.ID); err != nil {
			return err
		}
		d["Kinds"] = core.FileKinds
		d["Until"] = time.Now().In(a.Zone).AddDate(0, c.policy.Int("retention_months"), 0).Format("2006-01-02")
		d["People"], err = a.People(c, c.who, st.ID)
		return err
	})
	page("/studies/{id}/files", files)
	action("/studies/{id}/files", func(c *ctx) (string, error) {
		pid, err := core.ParseRef("P", c.form("participant"))
		if err != nil {
			return "", err
		}
		return at(c, "/files?done=added"), a.AddFile(c, c.who, c.id("id"), pid, c.form("kind"), c.form("location"), c.form("delete_by"))
	}, files)
	action("/studies/{id}/files/{file}", func(c *ctx) (string, error) {
		do := c.form("do")
		if do != "deleted" && do != "keep" {
			return "", core.UserErr("Choose what to do with the file")
		}
		return at(c, "/files?done=saved"), a.SettleFile(c, c.who, c.id("id"), c.id("file"), do == "deleted", c.form("delete_by"))
	}, files)
	action("/studies/{id}/purge", func(c *ctx) (string, error) {
		return "/retention?done=erased", a.Purge(c, c.who, c.id("id"), c.form("confirm"))
	}, overview)
}

func today(a *core.App) string { return time.Now().In(a.Zone).Format("2006-01-02") }

// refs reads a list of participant numbers.
func refs(list []string) ([]int64, error) {
	var ids []int64
	for _, r := range list {
		id, err := core.ParseRef("P", r)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func statementAnswers(c *ctx) []string {
	var out []string
	for i := 1; i <= 50; i++ {
		k := fmt.Sprintf("s%d", i)
		if !c.r.PostForm.Has(k) && !c.r.PostForm.Has(k+"_shown") {
			break
		}
		out = append(out, c.form(k))
	}
	return out
}

func application(c *ctx) core.Application {
	return core.Application{Name: c.form("name"), Email: c.form("email"), Phone: c.form("phone"), AI: c.form("ai"), Lang: c.lang.Code, Answers: answersGiven(c)}
}

// answersGiven reads the answers to a screener or survey, by question.
func answersGiven(c *ctx) map[int64][]string {
	in := map[int64][]string{}
	for k, v := range c.r.PostForm {
		var id int64
		if n, _ := fmt.Sscanf(k, "q%d", &id); n == 1 {
			in[id] = v
		}
	}
	return in
}

type languageRow struct {
	Lang    *lang.Language
	Missing []int // for each part, how many texts have no translation
}

// progress says how far each language has got.
func (s *Server) progress(c *ctx, w core.Wording) ([]languageRow, error) {
	var rows []languageRow
	for _, l := range s.App.Langs.Others() {
		have, err := s.App.Translated(c, w.Owner, l.Code)
		if err != nil {
			return nil, err
		}
		row := languageRow{Lang: l}
		for _, p := range w.Parts {
			row.Missing = append(row.Missing, p.Missing(have))
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// translation fills in the page for one language, with each text shown once.
func (s *Server) translation(c *ctx, w core.Wording, d data) error {
	l := s.App.Langs.Get(c.r.PathValue("code"))
	if l == lang.English {
		return core.ErrNotFound
	}
	have, err := s.App.Translated(c, w.Owner, l.Code)
	if err != nil {
		return err
	}
	seen, left := map[string]bool{}, 0
	var parts []core.Part
	for _, p := range w.Parts {
		once := core.Part{Name: p.Name}
		for _, t := range p.Texts {
			if !seen[t.Source] {
				seen[t.Source] = true
				once.Texts = append(once.Texts, t)
			}
		}
		left += once.Missing(have)
		if len(once.Texts) > 0 {
			parts = append(parts, once)
		}
	}
	d["W"], d["Lang"], d["Have"], d["Parts"], d["Left"] = w, l, have, parts, left
	return nil
}

func translated(c *ctx) map[string]string {
	out := map[string]string{}
	texts := c.r.PostForm["text"]
	for i, source := range c.r.PostForm["source"] {
		if i < len(texts) {
			out[source] = texts[i]
		}
	}
	return out
}

func (s *Server) publicRoutes(public func(string, pageFunc), action func(string, actionFunc, pageFunc)) {
	a := s.App
	agreed := func(c *ctx) error {
		if c.form("agree") != "on" {
			return core.UserErr("Tick the box to say you have read how your details will be used")
		}
		return nil
	}
	// screener loads the study behind a screener link and settles the language.
	screener := func(c *ctx) (core.Study, []core.Question, error) {
		st, err := a.PublicScreener(c, c.r.PathValue("token"))
		if err != nil {
			return st, nil, err
		}
		qs, err := a.Questions(c, st.ID)
		if err == nil {
			_, err = c.offer(st.Ref(), c.r.URL.Path, "", core.ScreenerPart(st, qs))
		}
		return st, qs, err
	}
	screen := func(c *ctx) (string, string, data, error) {
		st, qs, err := screener(c)
		if err == nil && c.r.URL.Query().Has("thanks") {
			c.langs = nil
			return "thanks", "Thank you", data{"Text": "Your answers have been sent. If you are a match for this study, the research team will be in touch."}, nil
		}
		return "screen", st.Title, data{"S": st, "Questions": qs, "Posted": c.r.PostForm}, err
	}
	public("/screen/{token}", screen)
	action("/screen/{token}", func(c *ctx) (string, error) {
		st, _, err := screener(c)
		if err != nil {
			return "", err
		}
		if err := agreed(c); err != nil {
			return "", err
		}
		return c.r.URL.Path + c.keep("?thanks"), a.Screen(c, core.Actor{Name: "visitor", Via: core.ViaPublic}, st, application(c))
	}, screen)

	// joining loads the panel behind a sign-up link and settles the language.
	joining := func(c *ctx) (core.Panel, []core.Question, error) {
		x, err := a.PublicPanel(c, c.r.PathValue("token"))
		if err != nil {
			return x, nil, err
		}
		qs, err := a.PanelQuestions(c, x.ID)
		if err == nil {
			_, err = c.offer(core.PanelOwner(x.ID), c.r.URL.Path, "", core.PanelPart(x, qs))
		}
		return x, qs, err
	}
	join := func(c *ctx) (string, string, data, error) {
		x, qs, err := joining(c)
		if err == nil && c.r.URL.Query().Has("thanks") {
			c.langs = nil
			said := "You have joined. The research team will be in touch when there is a study that suits you."
			if x.Reviews(qs) {
				// The same for everyone, so it does not say whose answers matched.
				said = "Your answers have been sent. The research team will look at them and may be in touch."
			}
			return "thanks", "Thank you", data{"Text": said}, nil
		}
		return "join", x.Name, data{"X": x, "Questions": qs, "Posted": c.r.PostForm}, err
	}
	public("/join/{token}", join)
	action("/join/{token}", func(c *ctx) (string, error) {
		x, _, err := joining(c)
		if err != nil {
			return "", err
		}
		if err := agreed(c); err != nil {
			return "", err
		}
		in := identity(c)
		in.Notes, in.Tags = "", ""
		return c.r.URL.Path + c.keep("?thanks"), a.JoinPanel(c, x, in, answersGiven(c))
	}, join)

	// own loads the study and person behind a personal link and settles the language.
	own := func(c *ctx) (core.Study, core.Person, []core.ConsentForm, error) {
		st, p, err := a.ByLink(c, c.r.PathValue("token"))
		if err != nil {
			return st, p, nil, err
		}
		forms, err := a.ConsentForms(c, st.ID)
		if err == nil {
			_, err = c.offer(st.Ref(), "/p/"+c.r.PathValue("token"), p.Lang, core.ConsentPart(st, forms))
		}
		return st, p, forms, err
	}
	mine := func(c *ctx) (string, string, data, error) {
		st, p, forms, err := own(c)
		if err != nil {
			return "", "", nil, err
		}
		d := data{"S": st, "P": p, "Path": c.base, "Q": c.keep(""), "Posted": c.r.PostForm, "Open": st.Status == "recruiting" || st.Status == "fieldwork"}
		if len(forms) > 0 {
			d["Form"] = forms[0]
		}
		if d["Booked"], err = a.PersonSlots(c, st.ID, p.ID); err != nil {
			return "", "", nil, err
		}
		if d["Surveys"], err = a.OpenSurveys(c, st, p); err != nil {
			return "", "", nil, err
		}
		d["Slots"], err = a.OpenSlots(c, st.ID)
		return "mine", st.Title, d, err
	}
	public("/p/{token}", mine)
	// self runs an action as the participant who holds the link.
	self := func(fn func(*ctx, core.Actor, core.Study, core.Person) (string, error)) actionFunc {
		return func(c *ctx) (string, error) {
			st, p, _, err := own(c)
			if err != nil {
				return "", err
			}
			q, err := fn(c, core.Actor{Name: p.Ref(), Via: core.ViaParticipant}, st, p)
			return "/p/" + c.r.PathValue("token") + c.keep(q), err
		}
	}
	action("/p/{token}/consent", self(func(c *ctx, who core.Actor, st core.Study, p core.Person) (string, error) {
		return "?done=agreed", a.Decide(c, who, st, p, c.num("version"), "online", statementAnswers(c), c.form("signature"), c.lang.Code)
	}), mine)
	action("/p/{token}/book", self(func(c *ctx, who core.Actor, st core.Study, p core.Person) (string, error) {
		return "?done=booked", a.Book(c, who, p, int64(c.num("slot")))
	}), mine)
	action("/p/{token}/withdraw", self(func(c *ctx, who core.Actor, st core.Study, p core.Person) (string, error) {
		if c.form("confirm") != "on" {
			return "", core.UserErr("Tick the box to confirm that you want to withdraw")
		}
		return "?done=withdrawn", a.Withdraw(c, who, st.ID, p.ID)
	}), mine)
	survey := func(c *ctx) (string, string, data, error) {
		st, p, err := a.ByLink(c, c.r.PathValue("token"))
		if err != nil {
			return "", "", nil, err
		}
		v, err := a.OpenSurvey(c, st, p, c.id("survey"))
		if err != nil {
			return "", "", nil, err
		}
		qs, err := a.SurveyQuestions(c, v.ID)
		if err == nil {
			_, err = c.offer(st.Ref(), c.r.URL.Path, p.Lang, core.SurveyPart(v, qs))
		}
		return "survey", v.Title, data{"V": v, "Questions": qs, "Path": "/p/" + c.r.PathValue("token"), "Q": c.keep(""), "Posted": c.r.PostForm}, err
	}
	public("/p/{token}/survey/{survey}", survey)
	action("/p/{token}/survey/{survey}", self(func(c *ctx, who core.Actor, st core.Study, p core.Person) (string, error) {
		return "?done=agreed", a.AnswerSurvey(c, who, st, p, c.id("survey"), answersGiven(c))
	}), survey)
	public("/p/{token}/session.ics", func(c *ctx) (string, string, data, error) {
		st, p, _, err := own(c)
		if err != nil {
			return "", "", nil, err
		}
		slots, err := a.PersonSlots(c, st.ID, p.ID)
		if err != nil || len(slots) == 0 {
			return "", "", nil, core.ErrNotFound
		}
		title := st.Title
		if t := c.words[title]; t != "" {
			title = t
		}
		download(c, "text/calendar; charset=utf-8", "session.ics", calendar(c.lang.T("Research session")+": "+title, slots[0]))
		return "", "", nil, nil
	})
}

func calendar(summary string, x core.SlotView) string {
	esc := strings.NewReplacer("\\", "\\\\", ";", "\\;", ",", "\\,", "\r", "", "\n", "\\n")
	const f = "20060102T150405Z"
	lines := []string{"BEGIN:VCALENDAR", "VERSION:2.0", "PRODID:-//MilUX//Research Participants//EN", "BEGIN:VEVENT",
		fmt.Sprintf("UID:session-%d-%s@research-participants", x.ID, x.StartsAt), "DTSTAMP:" + time.Now().UTC().Format(f),
		"DTSTART:" + x.Start().Format(f), "DTEND:" + x.Start().Add(time.Duration(x.Minutes)*time.Minute).Format(f),
		"SUMMARY:" + esc.Replace(summary), "LOCATION:" + esc.Replace(x.Location), "END:VEVENT", "END:VCALENDAR"}
	var b strings.Builder
	for _, l := range lines {
		// RFC 5545 folds lines at 75 octets.
		for len(l) > 73 {
			n := 73
			for n > 0 && l[n]&0xC0 == 0x80 {
				n--
			}
			b.WriteString(l[:n] + "\r\n ")
			l = l[n:]
		}
		b.WriteString(l + "\r\n")
	}
	return b.String()
}

func (s *Server) settingsRoutes(page func(string, pageFunc), action func(string, actionFunc, pageFunc)) {
	a := s.App
	page("/settings", func(c *ctx) (string, string, data, error) {
		return "settings", "Settings", data{"Updates": a.Updater != nil}, nil
	})

	account := func(c *ctx) (string, string, data, error) {
		tokens, err := a.Tokens(c, c.user.ID)
		if err != nil {
			return "", "", nil, err
		}
		id, err := a.UnlockUser(c)
		return "account", "Your account", data{"Tokens": tokens, "MacApp": s.MacApp, "Unlocks": id == c.user.ID}, err
	}
	page("/account", account)
	action("/account/unlock", func(c *ctx) (string, error) {
		if !s.MacApp {
			return "", core.ErrNotFound
		}
		if !s.limits.allow(fmt.Sprintf("password %d", c.user.ID)) {
			return "", core.UserErr("Too many attempts. Wait a minute and try again.")
		}
		// An administrator can allow it and link their account in one go.
		if c.form("allow") == "on" && !c.policy.On("mac_unlock") {
			if !core.CheckPassword(c.user.Password, c.form("password")) {
				return "", core.UserErr("Your password is not right")
			}
			if err := a.SetPolicy(c, c.who, core.Policy{"mac_unlock": core.On}); err != nil {
				return "", err
			}
		}
		return "/account?done=saved", a.SetUnlock(c, c.user, c.form("do") == "on", c.form("password"))
	}, account)
	action("/account/password", func(c *ctx) (string, error) {
		if !s.limits.allow(fmt.Sprintf("password %d", c.user.ID)) {
			return "", core.UserErr("Too many attempts. Wait a minute and try again.")
		}
		if err := same(c, "new"); err != nil {
			return "", err
		}
		return "/account?done=saved", a.ChangePassword(c, c.user, c.token, c.form("old"), c.form("new"))
	}, account)
	action("/account/tokens", func(c *ctx) (string, error) {
		secret, err := a.CreateToken(c, c.who, c.form("name"), c.num("days"))
		if err != nil {
			return "", err
		}
		// Shown in this response only, and never put in an address.
		s.render(c, http.StatusOK, "token", "Connect your assistant", data{"Secret": secret, "URL": a.URL + "/mcp"}, "")
		return "", nil
	}, account)
	action("/account/tokens/{id}/revoke", func(c *ctx) (string, error) {
		return "/account?done=removed", a.RevokeToken(c, c.who, c.id("id"))
	}, account)

	proposals := func(c *ctx) (string, string, data, error) {
		list, err := a.Proposals(c, c.who, "")
		return "proposals", "Suggestions", data{"List": list}, err
	}
	page("/proposals", proposals)
	action("/proposals/{id}", func(c *ctx) (string, error) {
		d := c.form("decision")
		if d != "approve" && d != "reject" {
			return "", core.UserErr("Approve the suggestion or turn it down")
		}
		return "/proposals?done=" + map[string]string{"approve": "approved", "reject": "rejected"}[d], a.DecideProposal(c, c.who, c.id("id"), d == "approve")
	}, proposals)

	admin := func(fn pageFunc) pageFunc {
		return func(c *ctx) (string, string, data, error) {
			if !c.who.Admin() {
				return "", "", nil, core.ErrForbidden
			}
			return fn(c)
		}
	}
	policy := admin(func(c *ctx) (string, string, data, error) {
		return "policy", "Data and AI controls", data{"Kit": controlSections(c.policy, core.Kit), "Outside": controlSections(c.policy, core.Outside),
			"Presets": core.Presets, "Current": c.policy.PresetName(core.Kit | core.Outside), "Mail": a.Mailer != nil}, nil
	})
	page("/policy", policy)
	action("/policy", func(c *ctx) (string, error) {
		p := core.PresetPolicy(c.form("preset"), core.Kit|core.Outside)
		if p == nil {
			return "", core.UserErr("Choose a starting point")
		}
		return "/policy?done=saved", a.SetPolicy(c, c.who, p)
	}, policy)
	action("/policy/controls", func(c *ctx) (string, error) {
		return "/policy?done=saved", a.SetPolicy(c, c.who, controlsGiven(c))
	}, policy)

	users := admin(func(c *ctx) (string, string, data, error) {
		list, err := a.Users(c, c.who)
		d := data{"List": list, "SSO": a.SSO != nil, "PasswordHelp": "At least 12 characters. Give it to them in person or by phone."}
		if a.SSO != nil {
			d["PasswordHelp"] = "At least 12 characters. Leave it empty if they will sign in with " + a.SSO.Name + "."
		}
		return "users", "Team", d, err
	})
	page("/users", users)
	action("/users", func(c *ctx) (string, error) {
		return "/users?done=added", a.CreateUser(c, c.who, c.form("name"), c.form("email"), c.form("password"), c.form("role"))
	}, users)
	action("/users/{id}", func(c *ctx) (string, error) {
		return "/users?done=saved", a.UpdateUser(c, c.who, c.id("id"), c.form("do"), c.form("value"))
	}, users)

	retention := func(c *ctx) (string, string, data, error) {
		d := data{}
		var err error
		if d["Files"], err = a.FilesDue(c, c.who); err == nil && c.who.Admin() {
			d["People"], d["Studies"], err = a.Due(c, c.who)
		}
		return "retention", "Retention reviews", d, err
	}
	page("/retention", retention)
	action("/retention/{id}/keep", func(c *ctx) (string, error) {
		return "/retention?done=saved", a.KeepParticipant(c, c.who, c.id("id"), c.form("reason"))
	}, retention)

	updates := func(c *ctx) (string, string, data, error) {
		st, err := a.UpdateStatus(c.who)
		return "updates", "Updates", data{"U": st, "On": c.policy.On("update_checks")}, err
	}
	page("/updates", updates)
	action("/updates/look", func(c *ctx) (string, error) {
		// The first press also turns the control on.
		if given := controlsGiven(c); given["update_checks"] != "" {
			if err := a.SetPolicy(c, c.who, core.Policy{"update_checks": given["update_checks"]}); err != nil {
				return "", err
			}
			c.policy["update_checks"] = given["update_checks"]
		}
		return "/updates", a.LookForUpdate(c, c.who)
	}, updates)
	action("/updates/install", func(c *ctx) (string, error) { return "/updates", a.InstallUpdate(c, c.who, c.form("version")) }, updates)

	page("/audit", admin(func(c *ctx) (string, string, data, error) {
		var before int64
		fmt.Sscan(c.r.URL.Query().Get("before"), &before)
		list, err := a.AuditPage(c, c.who, before)
		if err != nil {
			return "", "", nil, err
		}
		n, broken := a.VerifyAudit(c)
		d := data{"List": list, "Count": n, "Broken": broken}
		if len(list) == 100 {
			d["Next"] = list[len(list)-1].ID
		}
		return "audit", "Audit log", d, nil
	}))
}

func (s *Server) recordRoutes(page func(string, pageFunc), action func(string, actionFunc, pageFunc)) {
	a := s.App
	requests := func(c *ctx) (string, string, data, error) {
		list, err := a.Requests(c, c.who, false)
		return "requests", "Data requests", data{"List": list}, err
	}
	page("/requests", requests)
	action("/requests/{id}", func(c *ctx) (string, error) {
		return "/requests?done=saved", a.CloseRequest(c, c.who, c.id("id"), c.form("outcome"), c.form("note"))
	}, requests)

	fields := func(c *ctx) (string, string, data, error) {
		if !c.who.Admin() {
			return "", "", nil, core.ErrForbidden
		}
		list, err := a.Fields(c)
		return "fields", "Your own fields", data{"List": list}, err
	}
	page("/fields", fields)
	action("/fields", func(c *ctx) (string, error) {
		return "/fields?done=added", a.AddField(c, c.who, core.Field{Label: c.form("label"), Choices: c.form("choices")})
	}, fields)
	action("/fields/{id}", func(c *ctx) (string, error) {
		return "/fields?done=removed", a.DeleteField(c, c.who, c.id("id"), c.form("confirm"))
	}, fields)

	templates := func(c *ctx) (string, string, data, error) {
		list, err := a.Templates(c)
		return "templates", "Message wording", data{"List": list, "Placeholders": strings.Join(core.Placeholders, ", "), "Langs": a.Langs.Others(),
			"HasReminder": slices.ContainsFunc(list, func(t core.Template) bool { return t.Reminder && t.Lang == "en" })}, err
	}
	page("/templates", templates)
	read := func(c *ctx) core.Template {
		return core.Template{ID: c.id("id"), Name: c.form("name"), Subject: c.form("subject"), Body: c.form("body"), Lang: c.form("lang"), Reminder: c.form("reminder") == "on"}
	}
	action("/templates", func(c *ctx) (string, error) {
		_, err := a.SaveTemplate(c, c.who, read(c))
		return "/templates?done=added", err
	}, templates)
	template := func(c *ctx) (string, string, data, error) {
		t, err := a.Template(c, c.id("id"))
		return "template", t.Name, data{"T": t, "Placeholders": strings.Join(core.Placeholders, ", "), "Langs": a.Langs.Others()}, err
	}
	page("/templates/{id}", template)
	action("/templates/{id}", func(c *ctx) (string, error) {
		if c.form("do") == "delete" {
			return "/templates?done=removed", a.DeleteTemplate(c, c.who, c.id("id"))
		}
		_, err := a.SaveTemplate(c, c.who, read(c))
		return "/templates?done=saved", err
	}, template)

	page("/incentives", func(c *ctx) (string, string, data, error) {
		list, totals, err := a.AllIncentives(c, c.who)
		return "incentives", "Incentives", data{"List": list, "Owed": core.Pounds(totals.Owed), "Given": core.Pounds(totals.Given)}, err
	})
	page("/incentives.csv", func(c *ctx) (string, string, data, error) {
		body, err := a.IncentivesCSV(c, c.who)
		if err == nil {
			download(c, "text/csv; charset=utf-8", "incentives.csv", body)
		}
		return "", "", nil, err
	})
}
