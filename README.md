# Research Participants

An open source kit for recruiting and managing user research participants. It runs on your own Mac, computer or server, and the data stays there.

A [MilUX](https://milux.co.uk) initiative, under the [MIT licence](LICENSE).

![A study's list of people, with their stage, screener result and consent](docs/images/people.png)

## What it does

- **People and panels.** Keep a list of participants, import one from a spreadsheet, and let people sign up to a panel.
- **Studies.** Each has a purpose, lawful basis, ethics status, gatekeeper approval and team. The kit can hold recruitment until those are in place.
- **Screeners.** Ask questions, set which answers qualify, and share a link or a QR code.
- **Consent.** Publish versioned consent forms, take consent online, in person or on paper, and record withdrawal.
- **Sessions, incentives and messages.** Offer times, let people book, track what is owed, prepare messages from approved wording, send reminders, and rest people between studies.
- **Panels.** Let people sign up, ask them questions, approve or decline them, and write to them all.
- **Your own fields.** Record what matters to your research on each person.
- **Surveys and diaries.** Ask people in a study some questions, once or after every shift.
- **Other languages.** Offer every page participants see in Welsh, or [a language you add](docs/languages.md).
- **Files kept elsewhere.** List where each recording and transcript is and when to delete it. When someone withdraws, theirs become due at once.
- **Data rights.** Keep a register of requests with the date to answer by. Export or erase everything held on one person, and get reminders when data is due for review.
- **AI assistants.** An MCP connector lets an assistant help, within limits you set. It works with [an agentic research service](docs/ai.md#working-with-an-agentic-research-service) or without one.

## Who decides what happens to the data

You do. Choose how strict each study is when you start it, so that strict and relaxed work can sit side by side. The list of people and your panels have their own settings, which start strict. An administrator can change any of the [data and AI controls](docs/controls.md).

| | Government and MOD | Standard | Permissive |
| --- | --- | --- | --- |
| AI assistants | Off | Suggest changes; a person approves | Act directly |
| What AI can see | Nothing | Participant numbers, never names | Participant numbers, never names, until you say otherwise |
| Public web forms and email | Off | On | On |
| Ethics and gatekeeper checks | Needed before recruiting | Optional | Optional |

Names, contact details, notes, answers, signatures and messages are encrypted on disk. Every change goes in an audit log that shows if it has been altered.

## Get started

**Mac.** Download the Mac zip from [Releases](https://github.com/MilUX-Ltd/research-participants/releases), unzip it and move the app to Applications. The app is not yet notarised by Apple, so the first time you need to allow it in System Settings, Privacy & Security. [More on the Mac app](docs/install.md#mac).

**Linux, a virtual machine or Docker.** See [Install](docs/install.md).

**From source**, with Go 1.27.5 or later:

```sh
go run github.com/milux-ltd/research-participants/cmd/participants@latest
```

Then open http://127.0.0.1:8321.

## Before you use it for real

This is an early release. Its author has reviewed it, but nobody independent has tested its security, and it holds no accreditation. Keep it on your own computer or private network until you have satisfied yourself, and your security and data protection leads, that it fits your work.

For government and defence research, read [the government and MOD guide](docs/government.md). It does not replace advice from your department, MODREC or your data protection officer.

## Documents

- [Install, back up and upgrade](docs/install.md)
- [Data and AI controls](docs/controls.md)
- [Releasing](docs/releasing.md)
- [Other languages](docs/languages.md)
- [AI assistants and agentic research](docs/ai.md)
- [Government and MOD research](docs/government.md)
- [Data protection impact assessment: a starter](docs/dpia.md)
- [Threat model and known risks](docs/security/threat-model.md)
- [Design decisions](docs/adr/)

## Take part

Questions, problems and ideas are welcome in [Issues](https://github.com/MilUX-Ltd/research-participants/issues). Never put real participant data in one. Report a security problem [privately](SECURITY.md). To change the code, read [Contributing](CONTRIBUTING.md).
