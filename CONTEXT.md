# Context

What the kit promises to stay the same between releases. A change here that breaks someone's setup needs a new major version, or a new minor version before 1.0.0.

- **Settings**: the environment variables in `docs/install.md`.
- **Commands**: `serve`, `mcp`, `backup`, `verify-audit`, `new-password`, `unlock` (for the Mac app), `health`, `phrases`, `version`.
- **Windows**: the two programs in the download, and the data folder in the local part of the profile. `cmd/participants/window_windows.go` is the window. Who can read a file is set in `internal/core/private_windows.go`, because Windows ignores Go's file modes. `windows/build.sh` builds it on any system.
- **Files**: `participants.db` and `participants.key`. Language files in `languages/`. The database updates itself on start. Released migrations are never edited.
- **Updates**: `internal/update` finds, checks and unpacks a new Mac app. The program then stops with code 75, and `mac/main.swift` swaps the inside of the bundle. See `docs/releasing.md` for the signing key.
- **Controls**: the keys in `docs/controls.md`. Each says where it applies: the kit, people and panels, or a study. `App.Policy` gives the first two and `App.StudyPolicy` gives a study's. A new control starts at its government value.
- **Connector**: tool names, arguments and the fields they return, in `docs/ai.md`.
- **Research pack**: file names, the fields at the top of a participant page, and the CSV columns.
- **Import and export**: the CSV columns and the JSON export.
- **Links already sent out**: `/p/…`, `/screen/…` and `/join/…`.

Words we use: a **participant** is a person in the kit; **people** in a study are the participants added to it; a **panel** is a standing group; a **sign-up** is someone asking to join one, who may be waiting, a member or declined; **your own fields** are ones an organisation adds to a person's record; a **session** is a booked time; a **suggestion** is an assistant's change waiting for a person; a **file** is a record of where something is kept outside the kit; **wording** is approved text for a message; a **survey** is a set of questions for people who have already agreed to take part; a **control** is one setting in Data and AI controls; a study's **rules** are its own copy of the controls that apply to studies.
