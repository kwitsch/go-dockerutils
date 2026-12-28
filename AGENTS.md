# Repository instructions

## Language

Keep this repository entirely in English: all text, code, identifiers, comments, log messages, documentation, commit messages, branch names, pull request titles and descriptions, issues, and review comments. This applies even when the conversation with the user is in another language.

## Project

A public Go library with helpers for programs in containers. `README.md` describes how to use it.

| Path                      | Content                                                                      |
| ------------------------- | ---------------------------------------------------------------------------- |
| `doc.go`                  | documentation of the root package                                            |
| `go-dockerutils_linux.go` | starts the process reaper on import                                          |
| `go-dockerutils_other.go` | the same import on other systems, without a reaper                           |
| `config/`                 | `Load`: default tags, environment variables and Docker secrets into a struct |
| `net/`                    | `PreResolver`: name resolution with a DNS server that is found by name       |

## Commands

```bash
go test ./...                                # unit tests
go test -race ./...                          # as in CI
golangci-lint run                            # linters and format check
golangci-lint fmt                            # format
go mod tidy -diff                            # go.mod and go.sum are tidy
actionlint                                   # workflows
GOOS=windows go vet ./...                    # type check for another system
```

The test of the reaper only runs as process 1 and is skipped otherwise. On Linux, a user namespace is enough:

```bash
CGO_ENABLED=0 go test -c -o /tmp/reaper.test . && unshare -Urpf --mount-proc /tmp/reaper.test -test.v
```

The race detector needs a 48-bit address space on arm64. On a Raspberry Pi it fails with `unsupported VMA range`; run the tests without `-race` there and leave the race check to CI.

## Behavior to preserve

- The module path, all exported identifiers and the names of the packages are used by other modules. Do not rename or remove them, even where a linter dislikes the name.
- Importing the root package starts the reaper. It must stay silent apart from the two lines it prints on import.
- The struct tags of `PreResolver` and the rules of `config.Load` for names, order and empty values decide which environment variables a program understands. A change can break its users without a compiler error, so name it in the pull request.
- `config.Load` never returns an error because `/run/secrets` is missing or cannot be listed: the program may run outside of a container. A secret with the prefix that cannot be read is an error.
- TLS certificates are verified unless the user sets `InsecureHttp`.
- Never print or return the value of a secret.

## Go

- Prefer the standard library; a new dependency is also a dependency of every user and needs a reason.
- Fix a linter finding instead of silencing it. A `//nolint` names its linter and gives the reason.

## Tests

- Write the test before the logic wherever possible. A bug fix starts with a regression test that fails without the fix.
- Unit tests do not depend on an external network: a DNS server on the loopback address, `httptest` for HTTP, a temporary directory for secrets.
- `config.Load` changes the environment of the process. Its tests do not run in parallel and register every variable with `t.Setenv`.

## CI and releases

- `ci.yml` runs on every pull request and on `main`: linters, tests with the race detector, the test of the reaper as process 1 of a container, a type check for Windows and macOS. It needs no secrets.
- A release is a git tag such as `v0.0.9`. There is no workflow for it.
- Actions are pinned to a commit with the version as a comment; Dependabot updates them. The versions of `golangci-lint` and `actionlint` in `ci.yml` are raised by hand.

## Commits and pull requests

- Do not commit to `main`. Work on a branch and open a pull request.
- Do not add a `Co-authored-by:` trailer or a `Generated with` footer.
