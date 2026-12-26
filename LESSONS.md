# Lessons

Newest first. One line each: what happened, and what to do about it.

- 2026-12-26. Go's file modes, such as 0600, do nothing on Windows, and nothing says so. Set the access list, and test it by asking who can open the file (AT-52, AT-53).
- 2026-12-26. The usual settings folder on Windows can be copied to a company server at sign-out. Keep data in the local part of the profile.
- 2026-12-26. "Keep two administrators" is no help to someone running the kit alone on a Mac. Give the smallest set-up its own way back in (AT-47).
- 2026-12-26. Many people are not administrators of their own Mac. They may own an app in Applications and still not be allowed to move it. Change what is inside the app, not the app.
- 2026-12-25. How strict to be was asked once, for the whole kit, at set-up. The first person to use it for real saw at once that it belongs to each study. Ask where a decision is made in the work before deciding where to store it.
- 2026-12-25. A consent form can be half translated, or go out of step when the English changes. Translations are keyed by the English text, so they lapse by themselves (AT-34).
- 2026-12-25. Some sign-in providers send an email address that nobody has checked. Tie an account to the provider's own number for a person, and use the address once at most (AT-32).
- 2026-12-25. Go does not know that the acceptance tests build the program, so it can reuse an old pass. Run tests with `-count=1`.
- 2026-12-25. The Mac and Linux programs do not contain the same libraries. A check on one says nothing about the other. The first 0.4.1 release run failed on this, because pull requests only ran the tests on Linux.
- 2026-12-25. Adding a library means adding its licence and any notice to `THIRD_PARTY.md`. Two were missed until AT-40 checked.
- 2026-12-25. Tags cannot be pushed from every place a change is made. A person starts the release from the Actions page, and the version comes from the changelog, so the two cannot disagree.
- 2026-12-25. The `go` line in `go.mod` is the version that CI and the release build use, exactly. Left at 1.26.0 it would have shipped a binary with 43 known flaws in the standard library. Keep it at the newest patch release; the vulnerability check fails when it falls behind.
- 2026-12-25. An earlier "yes" to AI in one study outlived a later general "no". Consent needs a time as well as an answer. Test the order of events, not only the state (AT-17).
- 2026-12-25. A form that finds existing records by email address can widen access. Check visibility wherever an identifier can be typed (AT-18).
- 2026-12-25. `secure_delete` does not cover SQLite's write-ahead log. Empty the log after an erasure.
