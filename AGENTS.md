## Language
- Write to the user in Traditional Chinese (zh-TW). Write issues, PR bodies, commit messages, `GLOSSARY.md` and ADRs in zh-TW by the `ste-zht` sentence rules R1–R17, with the structure from `pr` for PR bodies and `domain-modeling` for `GLOSSARY.md` and ADRs.
- Write agent docs (`AGENTS.md`, `CODING_STANDARDS.md`, `docs/agents/`) in English, by `writing-for-agents`.
- Commits follow Conventional Commits: English type and scope, zh-TW subject and body, e.g. `feat(screen): 首頁頁首的月支出改用貨幣符號格式`.

## Done, continue, stop
- **Done**: `go run ./cmd/check` green, review has no open findings, the PR is open. When a screen changed, also run `KURAMAI_SCREENS=<dir> go test ./app/ios -run TestScreenCheck` and verify its PNGs against `DESIGN.md`.
- **Device check**: dispatch `ios.yml` on the branch with `-f publish=true`. It publishes 「Kuramai 測試」 to the SideStore source, where the user updates it; hand every device build over this way.
- **Continue** while the next step needs no input from the user. Put the status and the next action in the same message.
- **Stop and ask** when the same error survives 3 fixes, a decision belongs to the user, or review round 3 still has findings. Also stop and ask before deleting real data (a reset of the local or test ledger does not count), force-pushing, changing anything outside the repo, or modifying production R2 resources by hand.

## iPhone UI
- Before writing or reviewing `app/ios` views, read `DESIGN.md`.

## Agent skills
- For `app/ios` or MyGo work, pair `mygo-maintenance` with `mygo-docs` and query `go run ./cmd/mygodocs` instead of reading `GOMODCACHE` directly (including via `fastsh` MCP).
- For `code-review`, run Standards and Spec in parallel via `go run ./cmd/codexreview -base <ref> -job Standards=<file> -job Spec=<file> [-file <path>]` (embeds diff/files, 300s timeout, `-o` capture; prefer `fastsh` with `timeout_ms: 150000` over the sandboxed shell, which blocks `~/.codex/config.toml` and network); if `codex` is unavailable, run two parallel read-only subagents instead.
User-installed skills named in these docs (outside `.agents/skills/`) are installed per agent; if one is missing, follow the doc's own steps and note the missing skill in your report.

### Issue tracker
Issues are tracked in GitHub Issues (JayWu07291/kuramai) via the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels
Default labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs
Single-context: one `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
