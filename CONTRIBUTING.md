# Contributing

Thank you. Open an issue before a large change, so that we can agree what it is for.

1. You need Go 1.27.5 or later. `go run ./cmd/participants` starts the kit; set `PARTICIPANTS_DATA` to a scratch folder first.
2. Read [CLAUDE.md](CLAUDE.md). It is written for AI assistants, and the rules are the same for people.
3. Write a test that fails, then make it pass.
4. Run `gofmt -l . && go vet ./... && go test -count=1 ./...`.

Use invented people in tests, screenshots and issues. Say in the pull request if an AI assistant wrote part of the change. By contributing, you agree that your work is under the MIT licence.

Be kind. Assume good intent, and say what would make a change better.
