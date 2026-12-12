## Language
- Write to the user in Traditional Chinese (zh-TW). Write issues, PR bodies, commit messages, `GLOSSARY.md` and ADRs in zh-TW by the `ste-zht` sentence rules R1–R17, with the structure from the `pr` skill for PR bodies and the `domain-modeling` skill for `GLOSSARY.md` and ADRs. Keep code, identifiers, commands and technical terms in English.
- Write agent docs (`AGENTS.md`, `CODING_STANDARDS.md`, `docs/agents/`) in English, by the `writing-for-agents` skill.
- Commits follow Conventional Commits: English type and scope, zh-TW subject and body, e.g. `feat(screen): 首頁頁首的月支出改用貨幣符號格式`. The body says what changed and why.

## Done, continue, stop
- **Done**: `go run ./cmd/check` green, review has no open findings, the PR is open. When a screen changed, also run the screen check, `TestScreenCheck` in `app/ios/screens_test.go`, and compare its PNGs with the prototype.
- **Device check**: dispatch `ios.yml` on the branch with `-f publish=true`. It publishes 「Kuramai 測試」 to the SideStore source, where the user updates it; hand every device build over this way.
- **Continue** while the next step needs no input from the user. Put the status and the next action in the same message.
- **Stop and ask** when the same error survives 3 fixes, a decision belongs to the user, or review round 3 still has findings. Also stop and ask before deleting real data (a reset of the local or test ledger does not count), force-pushing, changing anything outside the repo, or modifying production R2 resources by hand.

## iPhone UI
- Before writing or reviewing `app/ios` views, read `E:/kuramai-iPhone/README.md` (the prototype, outside the repo) and follow its reading order.

## Agent skills
- For `app/ios` or MyGo work, pair `mygo-maintenance` with `mygo-docs`: look up pinned MyGo docs and Go signatures via `go run ./cmd/mygodocs` instead of reading, grepping, or sed-ing `GOMODCACHE` directly (including via `fastsh` MCP).
- For `code-review`, run the Standards and Spec sub-agents as two parallel `codex exec -m gpt-6.3-astra -c model_reasoning_effort=medium -c approval_policy=never -s read-only --ephemeral -` calls (piping each prompt on stdin).
The skills these docs name (`tdd`, `code-review`, `pr`, `ste-zht`, `writing-for-agents`, `domain-modeling`, `wayfinder`, `triage`, `grilling`, `prototype`, `diagnosing-bugs`) are the user's own, installed per agent. An agent without one follows the doc's own steps and says in the report which skill it lacked.

### Issue tracker
Issues are tracked in GitHub Issues (JayWu07291/kuramai) via the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels
Default labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs
Single-context: one `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
