# Research Participants

An open source kit for recruiting and managing user research participants. It runs on your own Mac, Windows or Linux computer, or a server, and the data stays there.

[Choose where to run it](#choose-where-to-run-it) · [Install it](#install-it) · [Use it](#use-it) · [User guide](docs/guide.md)

A [MilUX](https://milux.co.uk) initiative, under the [MIT licence](LICENSE).

![A study's list of people, with their stage, screener result and consent](docs/images/people.png)

## What it does

- **People.** Keep one list of participants, and import it from a spreadsheet if you have one.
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

## Choose where to run it

Every option is the same program with the same features. What changes is who can reach it.

| Where | Good for | Who can open it | Can participants use links? |
| --- | --- | --- | --- |
| [**Mac app**](docs/install.md#mac) | One researcher, or trying it out | Only you, on that Mac | No |
| [**Windows computer**](docs/install.md#windows) | One researcher, or trying it out | Only you, on that computer | No |
| [**Linux computer**](docs/install.md#linux-computer) | One researcher | Only you, on that computer | No |
| [**Private server**](docs/install.md#private-server), in your office or the cloud | A small team that can use SSH | People with a login on the server | No |
| [**Server with a web address**](docs/install.md#server-with-a-web-address) | A team whose participants sign up, consent and book online | Anyone can reach the sign-in page | Yes |

[Docker](docs/install.md#docker) is another way to run it on Linux or a server.

**Not sure? Start on your own computer.** You can [move everything to a server later](docs/install.md#move-to-another-computer).

Where links do not work, you go through the screener and consent form with each person, and send messages from your own email.

## Install it

**On a Mac** (macOS 13 or later):

1. Download the file ending in `mac.zip` from the [latest release](https://github.com/MilUX-Ltd/research-participants/releases/latest) and unzip it.
2. Move **Research Participants** to Applications and open it.
3. macOS will say that it cannot check the app, because Apple has not yet notarised it. Open System Settings, Privacy & Security, and choose **Open Anyway**.

**On Windows** (10 or 11, from version 0.8.0):

1. Download the file ending in `windows.zip` from the same page. Right-click it and choose **Extract All**.
2. Open **Research Participants** in the new folder. The kit opens in your browser.
3. Windows may say that it protected your PC, because the program is not signed yet. Choose **More info**, then **Run anyway**. If a computer that your organisation manages will not allow it, ask your IT team.

Keep the small window open while you work. Closing it stops the kit.

**On Linux**, download the `linux-amd64` file (or `linux-arm64` for an ARM processor) from the same page, then:

```sh
tar xzf participants-*-linux-*.tar.gz
cd participants-*/
./participants
```

Then open http://127.0.0.1:8321 in your browser. It runs until you press Ctrl and C.

**On a server or with Docker**, follow the [install guide](docs/install.md). It also covers backups, upgrades and forgotten passwords.

**From source**, with Go 1.27.5 or later: `go run github.com/milux-ltd/research-participants/cmd/participants@latest`

## Use it

1. **Create your account.** The first person to open the kit becomes its administrator.
2. **Copy the key file somewhere safe.** The front page says where it is. Without it, nobody can read the names again.
3. **Start a study** and choose how strict it is.
4. **Work down "What to do next"** on the study's page. It lists what the study needs before you can recruit.
5. **Add people**, take their consent, book sessions and record what happened.

![A new study's page, with a list of what to do next and which steps are done](docs/images/next-steps.png)

The [user guide](docs/guide.md) takes you through a whole study, from the first question to deleting the data.

## Before you use it for real

This is an early release. Its author has reviewed it, but nobody independent has tested its security, and it holds no accreditation. Keep it on your own computer or private network until you have satisfied yourself, and your security and data protection leads, that it fits your work.

For government and defence research, read [the government and MOD guide](docs/government.md). It does not replace advice from your department, MODREC or your data protection officer.

## Documents

**Using it**

- [User guide](docs/guide.md)
- [Data and AI controls](docs/controls.md)
- [AI assistants and agentic research](docs/ai.md)
- [Other languages](docs/languages.md)

**Running it**

- [Install, back up and upgrade](docs/install.md)
- [Government and MOD research](docs/government.md)
- [Data protection impact assessment: a starter](docs/dpia.md)
- [Threat model and known risks](docs/security/threat-model.md)

**Changing it**

- [Contributing](CONTRIBUTING.md)
- [Design decisions](docs/adr/)
- [Releasing](docs/releasing.md)

## Take part

Questions, problems and ideas are welcome in [Issues](https://github.com/MilUX-Ltd/research-participants/issues). Never put real participant data in one. Report a security problem [privately](SECURITY.md). To change the code, read [Contributing](CONTRIBUTING.md).
