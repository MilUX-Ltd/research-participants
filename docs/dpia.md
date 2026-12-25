# Data protection impact assessment: a starter

Copy this and finish it with your data protection lead. It covers what the kit does. Your research, your organisation and your setup need their own answers. Parts in *[brackets]* are yours.

## What is processed

| Data | Why | Where it is | Protected by |
| --- | --- | --- | --- |
| Name, email, phone, access needs, notes | To contact people and make taking part possible | Database | Encrypted fields |
| Role, affiliation, region, tags | To choose people | Database | Held against a participant number, not encrypted |
| Screener answers, some of which may be special category | To choose people | Database | Encrypted fields; sensitive answers are never given to AI |
| Consent decisions and signatures | To show that consent was given | Database | Decisions in clear, signatures encrypted |
| Survey and diary answers, some of which may be special category | The research itself | Database | Encrypted fields; sensitive answers are never given to AI; deleted when someone withdraws |
| Answers given when joining a panel, whether someone was approved, and messages to the panel | To run the panel | Database | Answers and messages are encrypted; deleted when someone leaves the panel or is erased. Someone declined comes up for deletion after a set number of days |
| Your own fields | You decide. Write the reason for each one here | Database | Encrypted; never given to AI; removing a field deletes its values |
| Language used, and the consent wording seen in it | To show that consent was informed | Database | Not encrypted |
| Sessions, incentives, messages | To run the research | Database | Message text encrypted |
| Where recordings and files are kept | To find and delete them | Database | Location encrypted, and removed once the file is marked as deleted |
| Notes of calls and meetings; data requests | To keep people informed and answer them in time | Database | Notes encrypted |
| Team names, emails, password hashes, single sign-on identity | Access | Database | Argon2id for passwords |
| Audit log | Accountability | Database | Participant numbers only; chained so that changes show |

The kit sets one cookie, for signing in, and a second for a few minutes during single sign-on. It has no analytics and contacts no outside service, apart from a mail server or sign-on provider if you set one up.

- Controller: *[your organisation]*
- Processors: *[whoever hosts the machine; your mail provider; whoever runs the model behind any AI assistant]*
- Lawful basis: *[set for each study]*. If you use special category data, also name the Article 9 condition.
- Number of people and how sensitive: *[…]*
- Retention: *[the kit's review period, and how long you keep backups]*

## Risks to people

| Risk | What the kit does | Left over | Your measures |
| --- | --- | --- | --- |
| The machine or a backup is stolen | Fields encrypted, with the key in its own file | The key sits beside the data by default | *[Disk encryption; key kept elsewhere]* |
| A colleague sees people they have no need to | Access by study; names can be hidden from researchers | Administrators see everything | *[Few administrators; joiners and leavers process]* |
| An AI provider receives personal data | Off by default; numbers in place of names; consent rule | Roles and free text can identify people | *[Where the model runs; contract; profile fields kept general]* |
| People feel they cannot refuse | Withdrawal without a reason; gatekeeper recorded | The kit cannot see pressure | *[How you invite people]* |
| Data is kept too long | Review dates and a retention page | Someone has to act on them | *[Who, and how often]* |
| A participant's link is passed on | Long random address; the page shows no contact details | Whoever has the link can act as them | *[Send links one to one]* |
| Free text holds more than it should | Prompts beside the fields | People type what they like | *[Guidance and spot checks]* |

## Rights

| Right | How |
| --- | --- |
| Access and portability | **Export everything held**, on the person's page, as JSON |
| Rectification | **Change these details** |
| Erasure | **Erase this person**. The number, the bare record of consent and the fact of any data request stay. Files held elsewhere become due, and their location is kept until you mark them as deleted. Backups are yours to delete |
| Restriction and objection | Set contact to paused or do not contact; withdraw them from a study |
| Automated decisions | A screener marks answers as qualifying or not. A person moves people between stages, unless you let an assistant act directly |

## Sign-off

*[Data protection lead, date, decision, review date]*
