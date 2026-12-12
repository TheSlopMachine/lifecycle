# AGENTS.md

Rules for AI agents in `lifecycle/`. Every rule is absolute.

| Need | Owner |
|---|---|
| Design, package map, contracts | `docs/PLAN.md` |
| Release history | `docs/CHANGELOG.md` |
| Make targets | `Makefile` |

## 1. Principles

- Pick the correct design, even when it takes a large refactor. A workaround that keeps the defect class is wrong.
- One fact, one owner, in code and in docs. Search for an existing helper before writing one.
- Fail closed. Unknown or failed state returns an error. Never `catch {}`, never a silent default.
- Errors match with `errors.Is` and `errors.As` on sentinels and typed errors, never by text.
- No dead code, no shims, no commented code.
- Lower packages never import higher ones. Only the root package imports cobra.
- The framework knows no program. Program names, paths and texts come from `Program`.

## 2. Writing

Plain and dense: one idea per sentence, short sentences, no filler. Full words in every identifier, file, flag, variable and message key (`configuration`, not `config`; `arguments`, not `args`). Accepted as is: `id`, `url`, `http`, `json`, `min`, `max`, `i`/`j` in short loops, `ctx`, `stdin`/`stdout`/`stderr`.

User-facing text answers one question: what is this, what do I do, what happened. Every user-facing text is a key in `text_en.go` and `text_ru.go` under `lifecycle.`. Add a key to both files together.

## 3. Commands

Use the `Makefile`:

| Target | Use |
|---|---|
| `make go-vet` | `go vet` for the host and for Linux, macOS, FreeBSD and Windows |
| `make go-test` | Tests (`PACKAGE=./configuration/...` while iterating, then one full run) |
| `make go-test-race` | Tests with the race detector |
| `make go-fmt`, `make go-fmt-check` | Apply or check `gofmt` |
| `make go-tidy` | `go mod tidy` |
| `make mutation-test` | Gremlins mutation tests (`MUTATION_PACKAGES=`, `MUTATION_DIFF=`) |
| `make check-go` | `go-fmt-check`, `go-vet`, `go-test`, and `scripts` tests |

Every change ends with `make check-go` clean.

## 4. Git

Read-only git is allowed. Commit only when instructed. Commits carry no AI attribution. Never reset or amend.

Push and tag only under `../llm-router/.agents/skills/release-workflow/SKILL.md`. It holds the approval gate, failed-release recovery, and the release order across lifecycle, llm-router and llm-packages.

## 5. Compatibility

- Follow strict Semantic Versioning (`MAJOR.MINOR.PATCH`) starting at `v1.0.0`:
  - Major (`vX.0.0`, with a `/vN` Go module path suffix for `N >= 2`): any breaking change to exported Go APIs or to runtime/packaging contracts (the lock record, the stop event name, the package marker, and the service names).
  - Minor (`vX.Y.0`): backwards-compatible features and additions.
  - Patch (`vX.Y.Z`): backwards-compatible bug fixes.
- A released configuration migration is frozen: never edited, never reused, never removed.
- Versions follow semver. `docs/CHANGELOG.md` keeps one unreleased entry at the top: `## Done (YYYY-MM-DD, vX.Y.Z)`, the latest tag bumped by the highest level among its items.
