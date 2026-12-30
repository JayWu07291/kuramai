## Language
- Write to the user, issues, PR bodies, commit messages, `GLOSSARY.md`, and ADRs in Traditional Chinese (zh-TW).
- Write agent docs (`AGENTS.md`, `CODING_STANDARDS.md`, `docs/agents/`) in English.
- Commits follow Conventional Commits: English type and scope, zh-TW subject and body, e.g. `feat(screen): 首頁頁首的月支出改用貨幣符號格式`.

## Done and stop
- **Done**: `go run ./cmd/check` green, review has no open spec bugs or standard violations, the PR is open. When a screen changed, also run `KURAMAI_SCREENS=<dir> go test ./app/ios -run TestScreenCheck` and verify its PNGs against `DESIGN.md`.
- **Device check** (only when the user asks): push the branch to the `github` remote, then dispatch `gh workflow run ios.yml --ref <branch> -f publish=true` to publish 「Kuramai 測試」 to SideStore.
- **Stop and ask** when the same error survives 3 fixes or a decision belongs to the user. Also stop and ask before deleting real data (a reset of the local or test ledger does not count), force-pushing, changing anything outside the repo, modifying production R2 resources by hand, or dispatching `ios.yml -f publish=true`.

## GitHub Actions mirror
- The `github` remote is the sole exception that uses `gh`: it hosts macOS (`ios.yml`, `ios-cache.yml`) and Windows (`cli.yml`) builds. Push `main` or release tags (`ios-v*`, `cli-v*`) to `github` when triggering those workflows.

## Domain, UI, and project skills
- Terms live in `GLOSSARY.md` and architecture decisions live in `docs/adr/`. Read relevant ADRs before changing an area, and flag any conflict with an existing ADR explicitly instead of silently overriding it.
- Before writing or reviewing `app/ios` views, read `DESIGN.md`.
- For `app/ios` or MyGo work, pair `mygo-maintenance` with `mygo-docs` and query `go run ./cmd/mygodocs` instead of reading `GOMODCACHE` directly.
- For TanStack Source issue and PR conventions, see `docs/agents/issue-tracker.md`.
