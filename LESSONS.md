# Lessons

Newest first. One line each: what happened, and what to do about it.

- 2026-12-25. Tags cannot be pushed from every place a change is made. A person starts the release from the Actions page, and the version comes from the changelog, so the two cannot disagree.
- 2026-12-25. The `go` line in `go.mod` is the version that CI and the release build use, exactly. Left at 1.26.0 it would have shipped a binary with 43 known flaws in the standard library. Keep it at the newest patch release; the vulnerability check fails when it falls behind.
- 2026-12-25. An earlier "yes" to AI in one study outlived a later general "no". Consent needs a time as well as an answer. Test the order of events, not only the state (AT-17).
- 2026-12-25. A form that finds existing records by email address can widen access. Check visibility wherever an identifier can be typed (AT-18).
- 2026-12-25. `secure_delete` does not cover SQLite's write-ahead log. Empty the log after an erasure.
