# Changelog

This project follows [semantic versioning](https://semver.org).

## 0.8.0 (26 December 2026)

- **The kit runs on Windows.** Download it, unzip it and open **Research Participants**. It opens in your browser, and a small window shows that it is running. Close the window to stop it.
- Nothing is installed, and you do not need to be an administrator.
- Only your Windows account, the system and the computer's administrators can read the data and key files. The data stays on the computer, out of the settings that some organisations copy to a server.
- Windows warns about the program the first time, because it is not signed yet. A computer that your organisation manages may block it.
- Windows does not yet have updates from inside the app, or unlocking with a fingerprint or face.
- Mac, Linux and Docker have not changed.

## 0.7.0 (26 December 2026)

- **Open the Mac app with Touch ID or your Mac password.** Turn it on in Your account. It links one person at a time, and asks for the kit's own password once.
- It is off until an administrator allows it, and no preset does. The kit still locks after the idle time, and still asks for the second sign-in step where the controls ask for one.
- Linux and Docker have not changed.
- **A [user guide](https://github.com/MilUX-Ltd/research-participants/blob/main/docs/guide.md)**, from starting a study to deleting its data. The README and install guide now compare the places you can run the kit, and cover restoring a backup and moving to another computer.

## 0.6.0 (26 December 2026)

- **The Mac app can update itself.** It says when a new version is out, and an administrator presses a button to install it. The app closes and opens again with its data where it was.
- It never contacts GitHub until an administrator turns that on, in Settings, Updates. No preset turns it on.
- It installs only a newer version that is signed with this project's key.
- You need to install this version by hand once more. Updates from here on can come from inside the app.
- Linux and Docker are still updated by hand.
- **The only administrator can get back in after forgetting their password.** In the Mac app, choose "Forgotten your password?" or "Choose a New Password…" in the app's menu. It asks for Touch ID or your Mac password first. On a server, run `participants new-password` there to make a link that works once. Nothing you have recorded is lost.
- Set-up asks for the password twice, so a slip cannot lock you out.

## 0.5.0 (25 December 2026)

- **Each study has its own rules.** You choose how strict a study is when you start it, and studies can differ. Set-up no longer asks.
- People and panels are shared by every study, so they have their own settings. A new kit starts them at their strictest. No study can let AI see more of someone's own record than they allow.
- **Researchers can choose how strict their new study is**, up to a limit that an administrator sets. Only an administrator can change a study's rules afterwards.
- **Easier to get going.** The front page says what to do first, a new study asks only what it needs, and its page lists what is left to do with links to each step.
- The kit now shows where its data and key file are kept.
- When two studies ask for different rests between studies, the longer one counts.
- Someone who has said no to AI stays hidden from assistants, even where a study does not ask for agreement.

**When you upgrade**, every study keeps the rules it was working under. The limit for researchers starts at Government and MOD, so raise "How relaxed a researcher can make a new study" if they need more. "New studies start with AI allowed" is gone, because each study's level now says so. An assistant that creates a study starts it at the strictest level, closed to AI, until an administrator relaxes it.

## 0.4.1 (25 December 2026)

- The list of third-party software now includes the two libraries that came with single sign-on, with their licences and notice, and two that are only in the Mac version. Version 0.4.0 left them out. Nothing else has changed.

## 0.4.0 (25 December 2026)

- **Questions when people join a panel**, in every language the panel is translated into. Someone whose answers do not match waits for an administrator to decide. The kit never turns anyone down by itself.
- **Approve or decline sign-ups.** A panel can hold everyone until an administrator has looked. Someone declined, and held for no other reason, comes up for deletion after a number of days that you set.
- **Write to a whole panel.** Each person gets their own copy, and someone reads each one before it is sent.
- **Your own fields** on a person's record, with a list of choices if you want one. They are encrypted, searchable, and included in import and export. An assistant never sees them.
- One new control, "Days to keep someone declined for a panel". After an upgrade it starts at 30.

## 0.3.0 (25 December 2026)

- **Session reminders.** The kit prepares a reminder before each session from your approved wording. It can email it too, if you allow that.
- **Single sign-on** with OpenID Connect. It lets in people an administrator has already added. Administrators keep their passwords.
- **Other languages** on every page participants see. Welsh comes with the kit, not yet checked by a Welsh speaker, and you can add your own. Consent keeps the words the person saw.
- **Surveys and diary entries** for people who have agreed to take part, on their own page or filled in with a researcher.
- Five new controls: reminders and how early they go, passwords beside single sign-on, whose second step counts, and whether AI can read survey answers. After an upgrade each starts at its government value: reminders are prepared but not sent.
- An assistant can read survey answers with the new `survey_answers` tool, and the research pack includes them. Both leave out sensitive answers.

## 0.2.0 (25 December 2026)

- **Files.** List where each recording, transcript or form is kept and when to delete it. Withdrawal and erasure make a person's files due at once.
- **Contact log.** Note calls, meetings and letters on a person's page.
- **Rest between studies.** A new control stops people being asked again too soon. An administrator can make an exception. It starts at 30 days when you upgrade, whichever preset you use.
- **Data requests.** A register of people asking to see, correct or erase their data, with the date to answer by.
- **Message wording and copied studies.** Start from approved text, or from an earlier study's screener and consent form.
- **Incentives across studies**, on one page and as a CSV file.
- **Several people at once.** Add a panel to a study, or move everyone you tick.
- Moving one person between stages is now on their own page in the study.
- Releases are built with Go 1.27.5.

## 0.1.0 (25 December 2026)

The first version. It was not published as a download.

- Participants, panels, studies, screeners, versioned consent, sessions, incentives and messages.
- Administrator and researcher accounts, with a second sign-in step.
- 30 data and AI controls, with government, standard and permissive starting points.
- An MCP connector for AI assistants, over HTTP or started on the same computer.
- A pseudonymised research pack for analysis tools and agentic research services.
- Export, erasure, retention reviews and an audit log that shows tampering.
- Encrypted identity fields, with the key in a separate file.
- A Mac app, Linux builds, a systemd service and a container.
