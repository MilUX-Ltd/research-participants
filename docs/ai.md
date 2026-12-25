# AI assistants and agentic research

The kit has a connector for assistants that speak the [Model Context Protocol](https://modelcontextprotocol.io) (MCP). It is off until an administrator turns it on, and each study's own rules then decide whether AI is allowed there.

## What an assistant can never do

These hold whatever the controls say:

- see a consent signature, or an answer to a sensitive question
- see your own fields, or who joined a panel, was declined, or what they answered
- see where recordings and files are kept, the contact log, data requests or message wording
- add someone who is resting between studies
- send a message, make a participant's link, approve an incentive or mark one as given
- change the controls, open a study to AI, or update the app
- export or erase someone
- see or do more than the person whose token it holds

Everything else follows the [data and AI controls](controls.md). Each study has its own, so what an assistant can do in one may be refused in another. They are checked on every call, so a change takes effect at once. Each call is recorded in the audit log against the assistant's name.

## A study can only close things further

Someone can be in a strict study and a relaxed one. So the settings for people and panels are a limit for every study: if they keep profiles, contact details or notes from AI, no study can open them.

## Who an assistant can see

With "Hide anyone who has not agreed to AI processing" on, someone is visible only if they said yes:

1. An answer in the study's own consent form counts first.
2. If that form did not ask, their general answer counts.
3. Any later "no", in this study or anywhere else, beats an earlier "yes".
4. Someone who was never asked is hidden.

With it off, people who were never asked can be seen. Anyone whose latest answer is "no" stays hidden.

The assistant is told how many people were left out, so that it can say so.

Participant numbers are pseudonyms, and pseudonymised data is still personal data. In a small group a role and a region can identify someone. Keep profile fields general.

## Connect one

1. In Data and AI controls, allow AI assistants to connect.
2. Start a study as Standard or Permissive, or open an existing study's rules and turn on "Allow AI on the study".
3. In Settings, Your account, connect an assistant. Copy the token; it is shown once.
4. Give the assistant the address and token. For Claude Code:

```sh
claude mcp add --transport http participants http://127.0.0.1:8321/mcp --header "Authorization: Bearer rp_…"
```

Assistants that start a program themselves can run `participants mcp`, with `PARTICIPANTS_TOKEN` set and `PARTICIPANTS_DATA` pointing at the same data folder.

**The kit controls what it hands over. It does not control where the assistant sends it.** If your rules say data must stay on your premises, use an assistant whose model runs there.

## Tools

| Tool | What it does | Control |
| --- | --- | --- |
| `list_studies`, `get_study` | Studies open to AI | `ai_enabled`, the study's `ai_in_study` rule and its team's switch |
| `list_participants`, `get_participant` | Profiles by number | `ai_read_profile` |
| `list_study_people` | Stage, screener outcome, consent and answers | `ai_read_profile`, `ai_read_screener`, `ai_read_consent` |
| `consent_register` | Who agreed to what | `ai_read_consent` |
| `list_sessions` | Times and attendance | `ai_read_sessions` |
| `list_incentives` | Amounts and status | `ai_read_incentives` |
| `list_messages` | Text with placeholders | `ai_read_messages` |
| `survey_answers` | Surveys and diary entries by number, without sensitive answers | `ai_read_surveys` |
| `research_pack` | Files to start a research folder from | `ai_read_profile` |
| `list_suggestions`, `describe_policy` | Its own suggestions, and the controls in force | `ai_enabled` |
| `create_study` | Starts with the strictest rules, so a person must relax them before an assistant can work on it | `ai_write_studies` |
| `add_screener_question` | | `ai_write_studies` |
| `add_person`, `set_stage` | | `ai_write_recruitment` |
| `create_session`, `book_session` | | `ai_write_sessions` |
| `draft_message` | Drafts only | `ai_write_messages` |
| `add_incentive` | Records it as due | `ai_write_incentives` |

Tools about a study are always listed. If that study's rules refuse one, the assistant is told so.

A control set to "Needs approval" turns each change into a suggestion, which a person approves or turns down on the Suggestions page.

## Working with an agentic research service

If agents help with your analysis, this kit is where identities stop. The service works from participant numbers and never holds the list that turns a number into a name.

1. Recruit and take consent in the kit. Include an AI statement in the consent form.
2. Take the **research pack**: from the study page as a zip, or by the `research_pack` tool. It holds a page for each participant, a consent register, the session list and survey answers. Free-text answers can hold names, so check them first.
3. File transcripts and notes against the participant number. Take names out first; the kit does not do that for you.
4. Before an agent reads anything, check the register. Where `ai_processing` is not `yes`, a person does that work by hand.
5. When someone withdraws, the register changes. Take a new pack, and remove their material from the service.

The pack that a person downloads lists everyone and marks who has not agreed to AI. The pack an assistant fetches leaves them out.

The files are plain Markdown and CSV, so any service can read them. The first lines of a participant page are:

```yaml
type: participant
id: P-0001
study: S-001
role: "Logistics officer"
stage: took_part
consent: given
ai_processing: yes
```
