# Contributing to tradewind

Thanks for helping make tradewind better. This is a small, solo-maintained
library, so the process is deliberately short.

## Setup

- Go 1.27 (the only version CI tests).
- Clone the repo and run the checks below. No other tooling is required
  to build or test; `golangci-lint` is needed only for the lint step.

```sh
git clone https://github.com/alibaqbani/tradewind.git
cd tradewind
go mod tidy
```

## Checks every change must pass

Run these before opening a pull request:

```sh
go build ./...
go vet ./...
test -z "$(gofmt -l .)"
go test -race -count=1 ./...
golangci-lint run ./...
```

`golangci-lint` uses the pinned v2 configuration in `.golangci.yml`;
CI runs the same config. Keep `go.mod` and `go.sum` tidy
(`go mod tidy` must produce no diff).

There is deliberately no Makefile: the five commands above are the
whole workflow, and they are the same commands CI runs.

## Code style

- `gofmt` everywhere; no unnecessary comments (one-line why-comments only).
- Every exported identifier needs a doc comment that starts with its
  name and is a complete sentence. Document the zero value and
  concurrency safety where they matter.
- Keep the exported surface small: if a helper does not need to be
  public, keep it unexported. Do not add new exported names without a
  reason a consumer would use them.
- Errors are values: return them, wrap with `%w` when adding context,
  never discard with `_`. Error strings are lowercase and unpunctuated.
- No live order code, exchange API keys, secrets, strategies or
  signals — this library is paper-trading only. See the
  ["What is NOT in this repo"](README.md#what-it-is-not)
  section of the README.

## Commits

Write commits in the
[Conventional Commits](https://www.conventionalcommits.org/) style
(`feat:`, `fix:`, `docs:`, `chore:`, …), with a short summary line.
This keeps the changelog writable and makes a future automated release
process possible. Sign your commits off with `git commit -s`
(Developer Certificate of Origin).

## Pull requests

1. Fork the repo and branch from `main`.
2. Make the change, with tests for new behavior and updated docs
   (README, doc comments, `CHANGELOG.md` under `[Unreleased]`) where
   they apply.
3. Run the checks above.
4. Open the PR against `main`, fill in the pull request template,
   and link the issue it closes, if any.
5. One review is required before merge. CI must be green.

## Reporting bugs

Use the bug-report issue template and include a minimal reproduction,
the Go version, and the library version (or commit). Security issues
are different: **do not open a public issue** — see
[SECURITY.md](SECURITY.md).

## Code of conduct

Participation in this project is governed by our
[Code of Conduct](CODE_OF_CONDUCT.md). Be kind, be direct, assume good
faith.
