# Government and MOD research

The Government and MOD setting is the strictest. You choose it for each study, and a new kit uses it for everything outside a study too. This page says what it does, how it lines up with published guidance, and what it leaves to you. It is not legal, ethics or security advice.

## What it does

- No AI assistant can connect to the kit, or see the study.
- No public web forms and no email. You fill in screeners and consent with the participant, and send messages from your own system.
- A study cannot recruit until it has a purpose, a lawful basis, an ethics decision with its reference, a gatekeeper and a published consent form.
- Sensitive questions are off.
- An administrator approves each incentive.
- Researchers can only start studies at this level. An administrator can let them go further, and only an administrator can change a study's rules.
- Researchers see only their own studies, and cannot export identifiable data.
- Someone who has just taken part rests for 30 days before another study.
- A reminder is prepared before each session, for someone to send.
- If you set up single sign-on, only administrators can still use a password, and the kit asks for its own second step unless your provider says it did.
- Nobody is turned down for a panel automatically. An administrator decides, and the details of someone declined come up for deletion after 30 days.
- Records come up for review after 12 months, and people are signed out after 15 idle minutes.
- Unlocking the Mac app with Touch ID is off.
- A second sign-in step is needed whenever other computers can reach the kit.

## How it lines up with guidance

| Guidance | In the kit | Left to you |
| --- | --- | --- |
| [Collect the minimum, and keep consent matched to the data](https://www.gov.uk/service-manual/user-research/managing-user-research-data-participant-privacy) | Few required fields; consent held against the participant number | What you write in notes |
| Find and delete one participant's data on request | Export and erase on each person's page; a list of files held elsewhere; a register of requests | Deleting the files themselves, and backups |
| Delete contact details once you no longer need them | Review dates and a retention page | Deciding, and acting on it |
| [Recruit through the chain of command or a sponsor](https://www.digital.mod.uk/service-manual/ethics/before-you-meet-with-people) | Gatekeeper approval recorded before recruiting | Getting it |
| Taking part must be voluntary | Consent and withdrawal records; withdrawal frees any booking | Making sure rank or role puts no pressure on anyone |
| [Ethics approval under JSP 536](https://www.gov.uk/government/publications/defence-research-involving-human-participants-jsp-536) before approaching anyone, where it applies | Ethics status and reference, needed before recruiting | Deciding whether it applies, and applying |
| Incentives for defence people need approval | An administrator approves each one | Your organisation's own approval |
| Tell people the classification and how long you keep data | Space in the participant information | Writing it |

Use your department's own consent form and participant information. The starting text in the kit is a prompt, and it has not been approved by any department.

## Where to run it

- Use a machine that is allowed to hold this data. The kit has no accreditation, and installing it does not make a machine suitable.
- It is meant for personal data at OFFICIAL. **Do not put anything classified above that in it**, including in notes, study titles and locations.
- Participants' links to defence can be sensitive in themselves. So can a list of them. Think about aggregation as well as each record.
- Turn on full disk encryption. Keep the key file on a different disk or in your secrets store if you can.
- The kit makes no outbound connections, except to a mail server or a single sign-on provider if you set one up, and to GitHub if an administrator lets the Mac app look for new versions. No preset turns that on.

## If you want AI

Agree it with your data protection and security leads first, and settle where the model runs. Then:

1. Add an AI statement to the consent form.
2. In Data and AI controls, turn on "Allow AI assistants to connect". Leave "Only assistants on this computer" on.
3. Open the rules of each study that needs it and turn on "Allow AI on the study". Leave changes on "Needs approval". Other studies stay closed.

Read [AI assistants and agentic research](ai.md) for what an assistant can then see.
