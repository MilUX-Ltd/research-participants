package core

import (
	"fmt"
	"slices"
	"strconv"
)

// Policy is a set of controls: the kit's own, with those for people and panels,
// or a study's. Every control is described once, in Controls, which drives the
// settings pages, validation, the documentation test and the MCP describe_policy tool.
type Policy map[string]string

const (
	On  = "on"
	Off = "off"

	Approve = "approve"
	Allow   = "allow"
)

// Where a control applies. A study has its own copy of the ones marked InStudy.
type Where int

const (
	Kit     Where = 1 << iota // the program, accounts and connections
	Outside                   // people and panels, which are shared by every study
	InStudy
)

type Control struct {
	Where                   Where
	Key, Group, Label, Help string
	Options                 []string // empty means a whole number
	Min, Max                int
	// Values for the three presets, in the order of Presets.
	Preset [3]string
}

type Preset struct{ Key, Label, Help string }

var Presets = []Preset{
	{"government", "Government and MOD", "The strictest. AI is off, nothing is published or emailed, and ethics and gatekeeper approval are recorded before recruitment."},
	{"standard", "Standard", "For commercial and charity research. Forms and email are on. AI assistants see pseudonyms only, and a person approves every change they suggest."},
	{"permissive", "Permissive", "For low-risk research. AI assistants can act directly and read most records. Contact details stay hidden from AI until you turn them on."},
}

const (
	groupAccess   = "People and access"
	groupResearch = "Research safeguards"
	groupOutward  = "What can leave this computer"
	groupAI       = "AI: overall limits"
	groupAIRead   = "AI: what it can read"
	groupAIWrite  = "AI: what it can change"
)

// Groups in display order.
var Groups = []string{groupAccess, groupResearch, groupOutward, groupAI, groupAIRead, groupAIWrite}

var onOff = []string{On, Off}
var levels = []string{Off, Approve, Allow}

var Controls = []Control{
	{Key: "mfa", Where: Kit, Group: groupAccess, Label: "Second sign-in step", Help: "When people must use an authenticator app. \"When networked\" asks for it only when this server can be reached from other computers.", Options: []string{"always", "network", "never"}, Preset: [3]string{"network", "network", "never"}},
	{Key: "password_sign_in", Where: Kit, Group: groupAccess, Label: "Who can sign in with a password", Help: "Only matters once single sign-on is set up. Administrators always can, so that there is a way in when the provider is down.", Options: []string{"administrators", "everyone"}, Preset: [3]string{"administrators", "everyone", "everyone"}},
	{Key: "sso_second_step", Where: Kit, Group: groupAccess, Label: "Rely on the single sign-on provider for the second step", Help: "When off, the kit asks for its own code after single sign-on, unless the provider says that it asked for one.", Options: onOff, Preset: [3]string{Off, On, On}},
	{Key: "idle_minutes", Where: Kit, Group: groupAccess, Label: "Sign out after this many idle minutes", Help: "Applies to every user.", Min: 5, Max: 480, Preset: [3]string{"15", "30", "120"}},
	{Key: "mac_unlock", Where: Kit, Group: groupAccess, Label: "Unlock the Mac app with Touch ID", Help: "Mac app only. Someone links their account once, with its password. Touch ID or the Mac password then opens it.", Options: onOff, Preset: [3]string{Off, Off, Off}},
	{Key: "researcher_all_participants", Where: Kit, Group: groupAccess, Label: "Researchers can see every participant", Help: "When off, a researcher sees only people in the studies they belong to.", Options: onOff, Preset: [3]string{Off, Off, On}},
	{Key: "researcher_contact", Where: Kit, Group: groupAccess, Label: "Researchers can see names and contact details", Help: "When off, researchers work with participant numbers and an administrator handles contact.", Options: onOff, Preset: [3]string{On, On, On}},
	{Key: "researcher_export", Where: Kit, Group: groupAccess, Label: "Researchers can export identifiable data", Help: "Covers the CSV export of participants. Subject access exports are always for administrators.", Options: onOff, Preset: [3]string{Off, Off, On}},
	{Key: "researcher_study_rules", Where: Kit, Group: groupAccess, Label: "How relaxed a researcher can make a new study", Help: "A researcher chooses how strict a study is when they start it, up to this. Only an administrator can change a study's rules afterwards.", Options: []string{"government", "standard", "permissive"}, Preset: [3]string{"government", "standard", "permissive"}},

	{Key: "require_ethics", Where: InStudy, Group: groupResearch, Label: "Ethics decision needed before recruiting", Help: "A study cannot start recruiting until its ethics route is settled, for example \"review not needed\" or a favourable opinion with its reference.", Options: onOff, Preset: [3]string{On, Off, Off}},
	{Key: "require_gatekeeper", Where: InStudy, Group: groupResearch, Label: "Gatekeeper approval needed before recruiting", Help: "Records who gave permission to approach people, such as a sponsor or the chain of command.", Options: onOff, Preset: [3]string{On, Off, Off}},
	{Key: "require_consent", Where: InStudy, Group: groupResearch, Label: "Consent needed before a session is marked as done", Help: "Stops a session being recorded as having taken place for someone who has not consented.", Options: onOff, Preset: [3]string{On, On, Off}},
	{Key: "sensitive_questions", Where: Outside | InStudy, Group: groupResearch, Label: "Allow sensitive questions", Help: "Screener and survey questions on health, ethnicity, religion and other special category data.", Options: onOff, Preset: [3]string{Off, On, On}},
	{Key: "incentive_approval", Where: InStudy, Group: groupResearch, Label: "An administrator approves incentives", Help: "When off, researchers can record an incentive as given without approval.", Options: onOff, Preset: [3]string{On, Off, Off}},
	{Key: "rest_days", Where: InStudy, Group: groupResearch, Label: "Days of rest between studies", Help: "Someone who has just taken part cannot be added to another study for this long, unless an administrator chooses to. Use 0 for no rest.", Min: 0, Max: 730, Preset: [3]string{"30", "30", "0"}},
	{Key: "declined_days", Where: Outside, Group: groupResearch, Label: "Days to keep someone declined for a panel", Help: "After this they come up on the retention page to be erased, unless a study or another panel holds them too.", Min: 0, Max: 365, Preset: [3]string{"30", "30", "90"}},
	{Key: "retention_months", Where: Outside | InStudy, Group: groupResearch, Label: "Months to keep personal data", Help: "Sets the review date for each new participant, and for each study when it closes.", Min: 1, Max: 120, Preset: [3]string{"12", "24", "36"}},

	{Key: "public_forms", Where: Outside | InStudy, Group: groupOutward, Label: "Public web forms", Help: "Panel sign-up, screeners, and each participant's own page. When off, researchers fill these in with the participant.", Options: onOff, Preset: [3]string{Off, On, On}},
	{Key: "outbound_email", Where: Outside | InStudy, Group: groupOutward, Label: "Send email from this server", Help: "Needs a mail server in the configuration. When off, messages are prepared for you to send from your own mail system.", Options: onOff, Preset: [3]string{Off, On, On}},
	{Key: "update_checks", Where: Kit, Group: groupOutward, Label: "Look for new versions on GitHub", Help: "Mac app only. Once a day, the app asks GitHub which version is newest. It sends nothing about you or your data, but GitHub sees this computer's network address. Nothing is installed until an administrator says so.", Options: onOff, Preset: [3]string{Off, Off, Off}},

	{Key: "reminders", Where: InStudy, Group: groupOutward, Label: "Session reminders", Help: "\"Prepare\" writes each reminder for someone to send. \"Send\" emails it without anyone pressing a button, if email is on.", Options: []string{Off, "prepare", "send"}, Preset: [3]string{"prepare", "send", "send"}},
	{Key: "reminder_hours", Where: InStudy, Group: groupOutward, Label: "Hours before a session to remind people", Help: "Nobody is reminded of a session they booked later than this.", Min: 1, Max: 336, Preset: [3]string{"24", "24", "24"}},

	{Key: "ai_enabled", Where: Kit, Group: groupAI, Label: "Allow AI assistants to connect", Help: "The master switch for the MCP connector. When off, nothing below has any effect.", Options: onOff, Preset: [3]string{Off, On, On}},
	{Key: "ai_local_only", Where: Kit, Group: groupAI, Label: "Only assistants on this computer", Help: "Refuses connector requests from any other computer. It does not control where the assistant itself sends data; check the model you use.", Options: onOff, Preset: [3]string{On, On, Off}},
	{Key: "ai_require_consent", Where: Outside | InStudy, Group: groupAI, Label: "Hide anyone who has not agreed to AI processing", Help: "People who said no, or were never asked, are left out of everything an assistant sees.", Options: onOff, Preset: [3]string{On, On, Off}},
	{Key: "ai_in_study", Where: InStudy, Group: groupAI, Label: "Allow AI on the study", Help: "When off, no assistant can see the study, and its team cannot switch AI on.", Options: onOff, Preset: [3]string{Off, On, On}},

	{Key: "ai_read_profile", Where: Outside | InStudy, Group: groupAIRead, Label: "Participant profiles", Help: "Role, affiliation, region and tags, against a participant number.", Options: onOff, Preset: [3]string{On, On, On}},
	{Key: "ai_read_contact", Where: Outside | InStudy, Group: groupAIRead, Label: "Names and contact details", Help: "Identifies people to the assistant and to whoever runs its model. No preset turns this on.", Options: onOff, Preset: [3]string{Off, Off, Off}},
	{Key: "ai_read_notes", Where: Outside | InStudy, Group: groupAIRead, Label: "Notes and access needs", Help: "Free text about a person. It can identify them and may include health information.", Options: onOff, Preset: [3]string{Off, Off, Off}},
	{Key: "ai_read_screener", Where: InStudy, Group: groupAIRead, Label: "Screener answers", Help: "Free-text answers can contain names. Answers to sensitive questions are never shared with AI.", Options: onOff, Preset: [3]string{Off, On, On}},
	{Key: "ai_read_surveys", Where: InStudy, Group: groupAIRead, Label: "Survey answers", Help: "Free-text answers can contain names. Answers to sensitive questions are never shared with AI.", Options: onOff, Preset: [3]string{Off, On, On}},
	{Key: "ai_read_consent", Where: InStudy, Group: groupAIRead, Label: "Consent register", Help: "What each participant number agreed to. Signatures are never shared.", Options: onOff, Preset: [3]string{On, On, On}},
	{Key: "ai_read_sessions", Where: InStudy, Group: groupAIRead, Label: "Sessions", Help: "Times and attendance, against a participant number.", Options: onOff, Preset: [3]string{On, On, On}},
	{Key: "ai_read_incentives", Where: InStudy, Group: groupAIRead, Label: "Incentives", Help: "Amounts and status, against a participant number.", Options: onOff, Preset: [3]string{Off, On, On}},
	{Key: "ai_read_messages", Where: InStudy, Group: groupAIRead, Label: "Messages", Help: "The text as written, with placeholders in place of names and links.", Options: onOff, Preset: [3]string{Off, On, On}},

	{Key: "ai_write_studies", Where: Outside | InStudy, Group: groupAIWrite, Label: "Create studies and screener questions", Help: "\"Needs approval\" holds each change until a person accepts it.", Options: levels, Preset: [3]string{Approve, Approve, Allow}},
	{Key: "ai_write_recruitment", Where: InStudy, Group: groupAIWrite, Label: "Add people to studies and move them between stages", Help: "\"Needs approval\" holds each change until a person accepts it.", Options: levels, Preset: [3]string{Off, Approve, Allow}},
	{Key: "ai_write_sessions", Where: InStudy, Group: groupAIWrite, Label: "Create and book sessions", Help: "\"Needs approval\" holds each change until a person accepts it.", Options: levels, Preset: [3]string{Off, Approve, Allow}},
	{Key: "ai_write_messages", Where: InStudy, Group: groupAIWrite, Label: "Draft messages", Help: "An assistant can only draft. A person always sends.", Options: levels, Preset: [3]string{Off, Approve, Allow}},
	{Key: "ai_write_incentives", Where: InStudy, Group: groupAIWrite, Label: "Record incentives as due", Help: "An assistant can never approve or mark an incentive as given.", Options: levels, Preset: [3]string{Off, Approve, Allow}},
}

func control(key string) *Control {
	for i := range Controls {
		if Controls[i].Key == key {
			return &Controls[i]
		}
	}
	return nil
}

func presetIndex(key string) int {
	return slices.IndexFunc(Presets, func(p Preset) bool { return p.Key == key })
}

// PresetPolicy returns a preset's values for the controls that apply in where,
// or nil if there is no such preset.
func PresetPolicy(key string, where Where) Policy {
	i := presetIndex(key)
	if i < 0 {
		return nil
	}
	p := Policy{}
	for _, c := range Controls {
		if c.Where&where != 0 {
			p[c.Key] = c.Preset[i]
		}
	}
	return p
}

// checkChanges refuses anything that is not a control in where, or not one of its values.
func checkChanges(changes Policy, where Where) error {
	for k, v := range changes {
		c := control(k)
		if c == nil {
			return UserErr("There is no control called " + k)
		}
		if c.Where&where == 0 {
			if c.Where&InStudy != 0 {
				return UserErr(c.Label + ": each study has its own setting for this")
			}
			return UserErr(c.Label + ": this is set for the whole kit, not for one study")
		}
		if err := c.Check(v); err != nil {
			return err
		}
	}
	return nil
}

// Check reports the first invalid value.
func (c Control) Check(v string) error {
	if len(c.Options) > 0 {
		if !slices.Contains(c.Options, v) {
			return UserErr(fmt.Sprintf("%s: %q is not one of the choices", c.Label, v))
		}
		return nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < c.Min || n > c.Max {
		return UserErr(fmt.Sprintf("%s: enter a whole number from %d to %d", c.Label, c.Min, c.Max))
	}
	return nil
}

// looser says whether v gives more away than limit does. The presets run from
// strict to relaxed, so they show which way a control loosens.
func (c Control) looser(v, limit string) bool {
	at := func(x string) int {
		if len(c.Options) > 0 {
			return slices.Index(c.Options, x)
		}
		n, _ := strconv.Atoi(x)
		return n
	}
	way := at(c.Preset[2]) - at(c.Preset[0])
	if way == 0 && len(c.Options) == 2 {
		way = 1 - 2*at(c.Preset[0]) // towards the other choice
	} else if way == 0 && len(c.Options) > 2 {
		way = 1 // these are listed from off to allowed
	}
	return (at(v)-at(limit))*way > 0
}

// Get returns a control's value. A missing or invalid value falls back to the
// strictest preset, so an upgrade that adds a control starts it closed.
func (p Policy) Get(key string) string {
	c := control(key)
	if c == nil {
		panic("unknown policy control " + key)
	}
	if v, ok := p[key]; ok && c.Check(v) == nil {
		return v
	}
	return c.Preset[0]
}

func (p Policy) On(key string) bool { return p.Get(key) == On }

func (p Policy) Int(key string) int {
	n, _ := strconv.Atoi(p.Get(key))
	return n
}

// PresetName says which preset the controls in where match, or "custom".
func (p Policy) PresetName(where Where) string {
	for _, preset := range Presets {
		same := true
		for k, v := range PresetPolicy(preset.Key, where) {
			same = same && p.Get(k) == v
		}
		if same {
			return preset.Key
		}
	}
	return "custom"
}
