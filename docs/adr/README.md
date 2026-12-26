# Design decisions

Short records of choices that would be hard to undo. Add one when you make another.

## 1. One program, one file of data

A single Go program holds the web pages, the connector and SQLite. There is nothing else to install, which matters most on a locked-down laptop. The cost is that it runs on one machine at a time. That suits a research team; it would not suit a service with thousands of users.

## 2. No JavaScript

Pages are plain HTML forms. That allows a strict content security policy, works well with assistive technology, and leaves less to check. The cost is a page load for each action.

## 3. Encrypt identity in the fields, not only on the disk

Names and other identifying text are sealed before they reach the database, so a copied database or backup gives nothing away without the key. The cost is that names cannot be searched in SQL. The kit decrypts and searches in memory, which is fine for thousands of people.

## 4. Participant numbers everywhere outside the kit

`P-0001` is what assistants, research packs and the audit log use. Turning a number into a name happens only here. An agentic research service can then work without ever holding the key.

## 5. Strict by default, and every control separate

The government preset is what you get if a setting is missing or damaged, and what a new control starts as after an upgrade. Presets only fill in values; there is no hidden mode.

## 6. One set of rules under both doors

The web pages and the connector call the same functions, which check access and policy themselves. Neither can be more generous than the other by mistake.

## 7. AI suggests, and a person decides

A change can be off, need approval, or be allowed. Approval runs the change as the person who approved it, so it can never exceed what they could do themselves. Sending, erasing, exporting and changing controls are never offered to an assistant.

## 8. Refusing AI always wins

Someone's later "no" beats an earlier "yes" in any study. If the kit is wrong about someone, it is wrong in the direction of leaving them out.

## 9. Use a library to check single sign-on

Checking an identity token by hand is easy to get subtly wrong, so the kit uses `coreos/go-oidc` and `golang.org/x/oauth2`. The kit still decides who gets in: only people an administrator has added.

## 10. A translation belongs to the exact English

Translations are stored against the English text. Change the English and the old translation no longer applies, so nobody can agree to a form that says something else. The cost is translating again after a small edit.

## 11. A reminder is claimed before it is sent

If the kit stops at the wrong moment, a reminder may be left for a person to send. It is never sent twice.

## 12. A person turns people down

Answers can let someone join a panel at once. They can never decline them, because an automatic refusal is unfair to people with unusual answers and hard to explain. Those people wait for an administrator.

## 13. Your own fields live with the name

A team can name a field anything, so the kit cannot know how sensitive it is. Values are kept in the same encrypted record as names. The cost is that an assistant can never use them, even with every other control open.

## 14. Rules belong to the work

How strict to be depends on the study, so each study holds its own rules and one kit can run defence and low-risk research together. Two things are not one study's to decide. The kit itself, such as sign-in, has one setting. So do the people and panels that every study shares: a study can close someone's record to AI but never open it further than that shared setting. Where two studies disagree about rest, the longer one counts, and a "no" to AI in one holds in all of them.

Whoever starts a study chooses its level, up to a limit an administrator sets. Only an administrator changes it later, so a team cannot relax its own safeguards. This replaced one set of controls for the whole kit in 0.5.0.

## 15. The Mac app updates itself from GitHub releases

The releases are public already, so nothing else needs hosting. A project key signs a short note about each version, and the app trusts that key alone. GitHub's word, or a secure connection, is not enough, because an account can be taken over.

The app swaps the inside of its own bundle and leaves the bundle in place. Someone who owns the app can then update it without being the Mac's administrator. Sparkle does this job for many apps, but it is a large dependency for one button.

Contacting GitHub is off until someone chooses it, whatever the preset, because some sites must not make that call.

## 16. The computer that holds the data is the way back in

A kit with one administrator had no answer to a forgotten password. Someone who can run a command against the data folder already has the database and its key, so a link made there gives away nothing new. Emailing a link would need a mail server, and would make a mailbox the key to the kit. The Mac app makes the same link, after Touch ID or the Mac password, because a Mac may be left open on a desk.

## 17. Touch ID proves who is at the Mac, and nothing more

macOS tells the app that the owner of the Mac account is there. The app then runs the bundled program, which makes a link that signs in the one linked account. Nothing secret is kept, so there is nothing to steal or to break when the app updates. The cost is that the Mac account becomes the key to that person's kit, so an administrator has to allow it and the person has to link it. It never counts as the second step.

## 18. On Windows, the browser is the app

Double-clicking the program starts the kit, opens it in the person's own browser, and shows a small standard Windows window for stopping it. A window with the pages inside, like the Mac app's, would need a browser component, a second language or a large dependency. The cost is that the kit is one tab among many.

It is a zip and not an installer, because many people on managed computers cannot install anything. There are two copies of the program: Windows decides when a program is built whether it has a console, and typed commands need one.
