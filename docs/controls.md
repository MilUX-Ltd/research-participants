# Data and AI controls

Each control is set in one or more places.

- **Kit**: the program, accounts and AI connections. An administrator sets these in Settings.
- **People**: the list of people and the panels, which every study shares. An administrator sets these in Settings.
- **Study**: each study has its own. Whoever starts the study chooses how strict it is, and an administrator can then change each control.

A study can never open more of someone's own record to AI than the setting for people allows.
Each preset is a starting point, and every control can then be changed on its own. Each change is recorded in the audit log.

This page is generated: run `go test ./internal/core -run Controls -update`.

- **Government and MOD** (`government`). The strictest. AI is off, nothing is published or emailed, and ethics and gatekeeper approval are recorded before recruitment.
- **Standard** (`standard`). For commercial and charity research. Forms and email are on. AI assistants see pseudonyms only, and a person approves every change they suggest.
- **Permissive** (`permissive`). For low-risk research. AI assistants can act directly and read most records. Contact details stay hidden from AI until you turn them on.

## People and access

| Control | Set for | Government | Standard | Permissive | What it does |
| --- | --- | --- | --- | --- | --- |
| Second sign-in step<br>`mfa` | Kit | network | network | never | When people must use an authenticator app. "When networked" asks for it only when this server can be reached from other computers. |
| Who can sign in with a password<br>`password_sign_in` | Kit | administrators | everyone | everyone | Only matters once single sign-on is set up. Administrators always can, so that there is a way in when the provider is down. |
| Rely on the single sign-on provider for the second step<br>`sso_second_step` | Kit | off | on | on | When off, the kit asks for its own code after single sign-on, unless the provider says that it asked for one. |
| Sign out after this many idle minutes<br>`idle_minutes` | Kit | 15 | 30 | 120 | Applies to every user. |
| Unlock the Mac app with Touch ID<br>`mac_unlock` | Kit | off | off | off | Mac app only. Someone links their account once, with its password. Touch ID or the Mac password then opens it. |
| Researchers can see every participant<br>`researcher_all_participants` | Kit | off | off | on | When off, a researcher sees only people in the studies they belong to. |
| Researchers can see names and contact details<br>`researcher_contact` | Kit | on | on | on | When off, researchers work with participant numbers and an administrator handles contact. |
| Researchers can export identifiable data<br>`researcher_export` | Kit | off | off | on | Covers the CSV export of participants. Subject access exports are always for administrators. |
| How relaxed a researcher can make a new study<br>`researcher_study_rules` | Kit | government | standard | permissive | A researcher chooses how strict a study is when they start it, up to this. Only an administrator can change a study's rules afterwards. |

## Research safeguards

| Control | Set for | Government | Standard | Permissive | What it does |
| --- | --- | --- | --- | --- | --- |
| Ethics decision needed before recruiting<br>`require_ethics` | Study | on | off | off | A study cannot start recruiting until its ethics route is settled, for example "review not needed" or a favourable opinion with its reference. |
| Gatekeeper approval needed before recruiting<br>`require_gatekeeper` | Study | on | off | off | Records who gave permission to approach people, such as a sponsor or the chain of command. |
| Consent needed before a session is marked as done<br>`require_consent` | Study | on | on | off | Stops a session being recorded as having taken place for someone who has not consented. |
| Allow sensitive questions<br>`sensitive_questions` | People, Study | off | on | on | Screener and survey questions on health, ethnicity, religion and other special category data. |
| An administrator approves incentives<br>`incentive_approval` | Study | on | off | off | When off, researchers can record an incentive as given without approval. |
| Days of rest between studies<br>`rest_days` | Study | 30 | 30 | 0 | Someone who has just taken part cannot be added to another study for this long, unless an administrator chooses to. Use 0 for no rest. |
| Days to keep someone declined for a panel<br>`declined_days` | People | 30 | 30 | 90 | After this they come up on the retention page to be erased, unless a study or another panel holds them too. |
| Months to keep personal data<br>`retention_months` | People, Study | 12 | 24 | 36 | Sets the review date for each new participant, and for each study when it closes. |

## What can leave this computer

| Control | Set for | Government | Standard | Permissive | What it does |
| --- | --- | --- | --- | --- | --- |
| Public web forms<br>`public_forms` | People, Study | off | on | on | Panel sign-up, screeners, and each participant's own page. When off, researchers fill these in with the participant. |
| Send email from this server<br>`outbound_email` | People, Study | off | on | on | Needs a mail server in the configuration. When off, messages are prepared for you to send from your own mail system. |
| Look for new versions on GitHub<br>`update_checks` | Kit | off | off | off | Mac app only. Once a day, the app asks GitHub which version is newest. It sends nothing about you or your data, but GitHub sees this computer's network address. Nothing is installed until an administrator says so. |
| Session reminders<br>`reminders` | Study | prepare | send | send | "Prepare" writes each reminder for someone to send. "Send" emails it without anyone pressing a button, if email is on. |
| Hours before a session to remind people<br>`reminder_hours` | Study | 24 | 24 | 24 | Nobody is reminded of a session they booked later than this. |

## AI: overall limits

| Control | Set for | Government | Standard | Permissive | What it does |
| --- | --- | --- | --- | --- | --- |
| Allow AI assistants to connect<br>`ai_enabled` | Kit | off | on | on | The master switch for the MCP connector. When off, nothing below has any effect. |
| Only assistants on this computer<br>`ai_local_only` | Kit | on | on | off | Refuses connector requests from any other computer. It does not control where the assistant itself sends data; check the model you use. |
| Hide anyone who has not agreed to AI processing<br>`ai_require_consent` | People, Study | on | on | off | People who said no, or were never asked, are left out of everything an assistant sees. |
| Allow AI on the study<br>`ai_in_study` | Study | off | on | on | When off, no assistant can see the study, and its team cannot switch AI on. |

## AI: what it can read

| Control | Set for | Government | Standard | Permissive | What it does |
| --- | --- | --- | --- | --- | --- |
| Participant profiles<br>`ai_read_profile` | People, Study | on | on | on | Role, affiliation, region and tags, against a participant number. |
| Names and contact details<br>`ai_read_contact` | People, Study | off | off | off | Identifies people to the assistant and to whoever runs its model. No preset turns this on. |
| Notes and access needs<br>`ai_read_notes` | People, Study | off | off | off | Free text about a person. It can identify them and may include health information. |
| Screener answers<br>`ai_read_screener` | Study | off | on | on | Free-text answers can contain names. Answers to sensitive questions are never shared with AI. |
| Survey answers<br>`ai_read_surveys` | Study | off | on | on | Free-text answers can contain names. Answers to sensitive questions are never shared with AI. |
| Consent register<br>`ai_read_consent` | Study | on | on | on | What each participant number agreed to. Signatures are never shared. |
| Sessions<br>`ai_read_sessions` | Study | on | on | on | Times and attendance, against a participant number. |
| Incentives<br>`ai_read_incentives` | Study | off | on | on | Amounts and status, against a participant number. |
| Messages<br>`ai_read_messages` | Study | off | on | on | The text as written, with placeholders in place of names and links. |

## AI: what it can change

| Control | Set for | Government | Standard | Permissive | What it does |
| --- | --- | --- | --- | --- | --- |
| Create studies and screener questions<br>`ai_write_studies` | People, Study | approve | approve | allow | "Needs approval" holds each change until a person accepts it. |
| Add people to studies and move them between stages<br>`ai_write_recruitment` | Study | off | approve | allow | "Needs approval" holds each change until a person accepts it. |
| Create and book sessions<br>`ai_write_sessions` | Study | off | approve | allow | "Needs approval" holds each change until a person accepts it. |
| Draft messages<br>`ai_write_messages` | Study | off | approve | allow | An assistant can only draft. A person always sends. |
| Record incentives as due<br>`ai_write_incentives` | Study | off | approve | allow | An assistant can never approve or mark an incentive as given. |
