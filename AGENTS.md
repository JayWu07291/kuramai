## Language
- Write to the user in Traditional Chinese (zh-TW). Write issues, PR bodies, commit messages, `GLOSSARY.md` and ADRs in zh-TW by the `ste-zht` sentence rules R1–R17, with the structure from `pr` for PR bodies and `domain-modeling` for `GLOSSARY.md` and ADRs.
- Write agent docs (`AGENTS.md`, `CODING_STANDARDS.md`, `docs/agents/`) in English, by `writing-for-agents`.
- Commits follow Conventional Commits: English type and scope, zh-TW subject and body, e.g. `feat(screen): 首頁頁首的月支出改用貨幣符號格式`.

## Done, continue, stop
- **Done**: `go run ./cmd/check` green, review has no open spec bugs or standard violations, the PR is open. When a screen changed, also run `KURAMAI_SCREENS=<dir> go test ./app/ios -run TestScreenCheck` and verify its PNGs against `DESIGN.md`.
- **Device check** (only when the user asks): push the branch to the `github` remote, then dispatch `gh workflow run ios.yml --ref <branch> -f publish=true` to publish 「Kuramai 測試」 to SideStore.
- **Continue** while the next step needs no input from the user. Put the status and the next action in the same message.
- **Stop and ask** when the same error survives 3 fixes, a decision belongs to the user, or the Code review stop condition is met. Also stop and ask before deleting real data (a reset of the local or test ledger does not count), force-pushing, changing anything outside the repo, modifying production R2 resources by hand, or dispatching `ios.yml -f publish=true`.

## Code review
- Cap review at 3 rounds; if round 3 still has open spec bugs or standard violations, stop and ask the user.
- Prove a reported bug with a failing repro test; if the test goes red, treat it as a real bug.
- Treat any frontend or UI bug claim without concrete evidence (repro test, rendered output, or screenshot) as a non-bug.
- The implementer may push back on nitpicks or unsubstantiated regression claims with concrete reasoning instead of applying them blindly.

## GitHub Actions mirror
- The `github` remote is the sole exception that uses `gh`: it hosts macOS (`ios.yml`, `ios-cache.yml`) and Windows (`cli.yml`) builds. Push `main` or release tags (`ios-v*`, `cli-v*`) to `github` when triggering those workflows.

## iPhone UI
- Before writing or reviewing `app/ios` views, read `DESIGN.md`.

## Agent skills
- For `app/ios` or MyGo work, pair `mygo-maintenance` with `mygo-docs` and query `go run ./cmd/mygodocs` instead of reading `GOMODCACHE` directly.
User-installed skills named in these docs (outside `.agents/skills/`) are installed per agent; if one is missing, follow the doc's own steps and note the missing skill in your report.

### Issue tracker
See `docs/agents/issue-tracker.md`.

### Triage labels
Default labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs
Single-context: one `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
