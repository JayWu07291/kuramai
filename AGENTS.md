## Language
- Write user replies, issues, PRs, commits (Conventional Commits: English type/scope, zh-TW subject/body), `GLOSSARY.md`, and ADRs in Traditional Chinese (zh-TW).
- Write `AGENTS.md` in English.

## Verification and boundaries
- **Done**: `go run ./cmd/check` green, PR open. If `app/ios` screens changed, also run `KURAMAI_SCREENS=<dir> go test ./app/ios -run TestScreenCheck` and verify its PNGs against `DESIGN.md`.
- **Stop and ask** before deleting real data (resetting local or test ledgers excluded), force-pushing, changing anything outside the repo, modifying production R2 resources by hand, or dispatching `ios.yml -f publish=true`.
- **GitHub Actions mirror**: `github` is the sole remote that uses `gh` (macOS `ios.yml`/`ios-cache.yml` and Windows `cli.yml`). Push `main` or release tags (`ios-v*`, `cli-v*`) to `github` to trigger them. For a device check (only when asked), push the branch to `github` and run `gh workflow run ios.yml --ref <branch> -f publish=true` to publish 「Kuramai 測試」 to SideStore.

## Domain, UI, and platform rules
- Use `GLOSSARY.md` terms and read relevant `docs/adr/` before changing an area; flag any conflict with an existing ADR explicitly instead of silently overriding it.
- Before writing or reviewing `app/ios` views, read `DESIGN.md`. For `app/ios` or MyGo work, pair `mygo-maintenance` with `mygo-docs` and query `go run ./cmd/mygodocs` instead of reading `GOMODCACHE`.
- Check both iPhone and Windows PC whenever a change or decision touches local files, paths, encryption, concurrency, backup, or test/prod isolation.

## Rule enforcement
| Rule | Enforced by |
| --- | --- |
| No unnecessary comments, no `_Avoid_` glossary terms, no privacy leaks | `cmd/check` (`comments`, `avoid-words`, `privacy-guard`) |
| Pure `rules/`, no forbidden MyGo/UIKit APIs, single `AGENTS.md` | `.golangci.yml`, `cmd/check` (`ui-kit`, `doc-sizes`) |
| Subtest `t.Chdir` uses the subtest's own `*testing.T` (Windows) | `cmd/check` (`TestSubtestChdirUsesOwnTestingT`) |
| `.github/workflows/cli.yml` verify commands stay valid for `cmd/kuramai` | `cmd/kuramai` (`TestCLIWorkflowVerifyCommandsWork`) |
| Linux `TestScreenCheck` renders real CJK glyphs (auto-configured or fails) | `app/ios` (`TestMain`, `requireChineseFont`) |
| Package boundaries and UI layout invariants | `screen/imports_test.go`, `cmd/check` (`layoutcheck`, `mygo vet`) |
| Judgment calls (language, ADRs, `DESIGN.md`, stop-and-ask boundaries) | Review and human approval |
