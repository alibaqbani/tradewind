<!--
Thank you for contributing. Please fill in what applies and delete the
rest. See CONTRIBUTING.md for the checks every change must pass.
-->

## What / why

<!-- What does this change, and why is it needed? Link the issue it closes, if any. -->

Closes #

## Type of change

<!-- Mark the one that applies. -->

- [ ] Bug fix
- [ ] New feature
- [ ] Documentation
- [ ] Refactor / chore
- [ ] Breaking change (see below)

## Test evidence

<!-- Paste or describe the test output, for example `go test -race ./...`. -->

```text
```

## Docs / changelog

- [ ] README or doc comments updated (if behaviour or API changed)
- [ ] `CHANGELOG.md` updated under `[Unreleased]`

## Breaking change

<!-- If this changes or removes public API, describe the old behaviour,
the new behaviour, and what callers must do. Otherwise delete this
section. -->

## Checklist

- [ ] `go build ./...` passes
- [ ] `go vet ./...` passes
- [ ] `test -z "$(gofmt -l .)"` passes
- [ ] `go test -race -count=1 ./...` passes
- [ ] `golangci-lint run ./...` passes
