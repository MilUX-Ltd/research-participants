# Changelog

This project follows [semantic versioning](https://semver.org).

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
