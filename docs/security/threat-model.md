# Threat model and known risks

Written for 0.1.0, updated for 0.8.0, and reviewed when a release changes access, data or what faces the network. The review behind it was done by an AI assistant working from the code. **No independent test has been done**; that is [issue 17](https://github.com/MilUX-Ltd/research-participants/issues/17).

## What we protect

Who the participants are, what they said, and the fact that they took part. For some people, being on the list is the sensitive part.

## Where trust changes

1. A browser to the web pages: signed-in staff, participants holding a link, and strangers on public forms.
2. An assistant to the MCP connector. Its model may run anywhere, and may be misled by text it reads.
3. The program to its files.
4. The program to a mail server, if there is one.
5. The program to a single sign-on provider, if there is one. It is trusted to say who someone is, and not what they may do.

## Threats and answers

| Threat | Answer | Tested by |
| --- | --- | --- |
| Files or backup copied | AES-256-GCM on identifying fields, bound to the record; key in a separate file | AT-03, AT-15 |
| Someone else on the same Windows computer opens the files | An access list that names only the person, the system and administrators, on the data folder, the key, the database and backups; data kept in the part of the profile that stays on the computer | AT-52, AT-53 |
| Password guessing | Argon2id; lockout after ten failures; 30 form posts a minute for each address; second step on networked servers | AT-14, AT-21 |
| Stolen session | Cookie is HttpOnly, SameSite and, over HTTPS, Secure; idle and 12-hour limits; only a hash is stored | |
| Someone signs in as a colleague through single sign-on | Signature, audience, state, nonce and PKCE checked; only accounts an administrator added; tied to one identity after first use; unchecked addresses refused | AT-32 |
| Provider skips the second step | The kit asks for its own unless an administrator chooses to rely on the provider | AT-33 |
| The way back in for an administrator is misused | The link is made only on the computer that holds the data, by someone who can already read the database and its key; it works once, for 15 minutes; the second step stays on unless they say it is lost; both steps are in the audit log. The Mac app checks the owner with Touch ID or the Mac password | AT-47, AT-48 |
| Unlocking with Touch ID lets the wrong person in | Off under every preset; an administrator allows it and each person links their own account with its password; one account at a time; the link behind it works once, within a minute; the second step and idle time still apply; each unlock is in the audit log. Anyone with the Mac account can already read the database and its key | AT-50, AT-51 |
| Forged request from another site | Origin checks on every change; unknown host names refused | AT-14 |
| Script injection | Escaped templates; no JavaScript; strict content security policy | AT-14 |
| Researcher reaches another team's people | Checked in one place, below both the web and the connector; "not found" for both missing and hidden | AT-04, AT-11, AT-18 |
| First visitor claims a new server | Setup code from the server's log when it is networked | AT-16 |
| Assistant sees too much | Off by default; numbers only; consent rule; checked on every call | AT-08, AT-09, AT-17 |
| Assistant is misled into harm | It cannot send, erase, export or change controls; changes wait for a person under two of three presets | AT-10 |
| Stranger uses a public form to learn who is known | Same answer whether or not the address is known | |
| Stranger edits someone through a public form | A known record is never overwritten; a "yes" to AI is ignored, a "no" is honoured | |
| Someone agrees to a form whose translation is out of date | A page is offered only when all of its current English is translated; consent keeps the words shown | AT-34 |
| Reminders reach someone who has withdrawn, or go twice | Checked again when each is written; claimed before sending; sending needs two controls | AT-30, AT-31 |
| Survey answers outlive consent, or reach AI | Deleted on withdrawal and erasure; their own control; sensitive answers never shared | AT-36 |
| Someone is turned down by a machine, or learns which answers match | A person decides; everyone sees the same page afterwards | AT-37 |
| A declined sign-up is undone by trying again | The first sign-up stands | AT-37 |
| A panel message reaches someone who has left or must not be contacted, or shows who else got it | Checked again when each is opened and sent; one copy for each person | AT-38 |
| Your own fields leak | Kept in the same encrypted record as names; no assistant tool returns them | AT-39 |
| Recordings outlive consent or erasure | Files listed in the kit become due on withdrawal, purge or erasure, and stay on the retention page until someone settles them | AT-23 |
| New records leak to assistants | No connector tool reads files, contacts, requests or wording; core refuses them too | AT-24 |
| Log altered to hide something | Each entry is chained with a keyed hash; the database refuses edits | AT-13 |
| Spreadsheet formula in an export | Risky cells are prefixed | |
| A study's rules are relaxed by its own team | A researcher chooses up to a limit an administrator sets; only an administrator changes rules, in person, and each change is in the audit log | AT-41 |
| A relaxed study opens up someone who is also in a strict one | Settings for people limit every study; a "no" to AI and the longer rest hold everywhere | AT-25, AT-42 |
| A false update replaces the Mac app | Installed only if newer, signed with the project's key and matching the signed hash; an administrator presses the button; the key is held outside the repository and only `main` can use it | AT-44 |
| Looking for updates gives something away | Off under every preset; the request carries no version, account or data | AT-44 |
| Vulnerable or unlisted dependency | Few of them; checked for known problems and listed with their licences on every change | CI, AT-40 |

## Known risks

| Risk | Why it remains |
| --- | --- |
| Someone with full control of the machine can read everything | The running program needs the key. Use disk encryption and few accounts |
| The newest audit entries can be cut off without trace | The chain shows edits and gaps, but not a missing tail. Compare the count with a backup |
| Anyone with a participant's link can answer as them | Links stand in for accounts. They reveal no contact details, and stop working if public forms are off |
| Someone can apply to a study using another person's email address | Public forms do not confirm addresses. That adds the person's record to the study, where its team can see it |
| Someone can lock an account by guessing wrongly | Lasts 15 minutes. Limit who can reach the server |
| Role, affiliation, region, tags, study titles and session places are not encrypted | They are needed for searching, or are not about one person. Do not put names in them |
| A file nobody listed is never flagged, and "deleted" is someone's word | The kit does not open or delete files held elsewhere |
| A session outlives a block at the single sign-on provider | The provider is asked only at sign-in. Disable the person in the kit as well |
| With `PARTICIPANTS_OIDC_TRUST_EMAIL` on, whoever controls addresses at the provider can claim an account that has not been used yet | Some providers do not say whether an address was checked. Off unless you set it |
| Text in a language file or a translation may be wrong | The kit checks for gaps, not meaning. Have it read by someone fluent |
| The names of your own fields and their choices are not encrypted | They describe the form, not a person. Do not put anything sensitive in them |
| Whoever can change `main`, or holds the update key and can publish a release, can offer a program to every Mac with updates on | True of any self-updating app. A merge that adds a version is built, signed and published without another person's approval. Limit who can change `main`, keep the key as [Releasing](../releasing.md) says, or leave updates off |
| Someone who controls the network can hide a new version | The app cannot tell "none" from "blocked". The page shows when it could not ask |
| On Windows, a data folder that already had other things in it keeps its own access list | The kit does not change who can open files that are not its own. The key and database are still private, but recent changes sit for a while in a file beside them, with names encrypted. Use an empty folder |
| A drive without access lists, such as many USB sticks, cannot keep files private on Windows | The kit says so in its log, which the window does not show |
| The Windows program is not signed | Windows warns about it, and cannot tell a changed copy from a real one. Check the download against its published hash |
| The Mac app is not notarised | [Issue 13](https://github.com/MilUX-Ltd/research-participants/issues/13). Check the download against its published hash |
