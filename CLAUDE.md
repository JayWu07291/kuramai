## Language
- Write to the user in Traditional Chinese (zh-TW). Write issues, PR bodies, commit messages, `GLOSSARY.md` and ADRs in zh-TW by the `ste-zht` sentence rules R1–R17, with the structure from the `pr` skill for PR bodies and the `domain-modeling` skill for `GLOSSARY.md` and ADRs. Keep code, identifiers, commands and technical terms in English.
- Write agent docs (`CLAUDE.md`, `CODING_STANDARDS.md`, `docs/agents/`) in English, by the `writing-for-agents` skill.
- Commits follow Conventional Commits: English type and scope, zh-TW subject and body, e.g. `refactor(web): 前端從 Preact 換成 React 19`. The body says what changed and why.

## Python
Run Python through uv (`uv add`, `uv run pytest`), never conda.

## Done, continue, stop
- **Done**: tests green, review has no open findings, the screen check passes when a screen changed, the PR is open.
- **Continue** while the next step needs no input from the user. Put the status and the next action in the same message.
- **Stop and ask** when the same error survives 3 fixes, a decision belongs to the user, or review round 3 still has findings. Also stop and ask before deleting data, force-pushing, changing anything outside the repo, applying a D1 migration, or deploying to production by hand.

## Topics

### Workflow
One issue, one PR: how a spec splits into tickets, where a session ends, branching, TDD, review, merging, high-risk changes and the end-of-session report. See `docs/agents/workflow.md`.

### Testing
Before writing a test: the seams (Go rules package, new Worker API, and the old seams kept until the switch), their fakes, the JSON examples in `api-examples/`, and what makes a good test. See `docs/agents/testing.md`.

### Cloudflare
`cf` for the new Worker, Wrangler for the old `ledger` Worker; deploying, D1, rollback and the local Cloudflare tools. See `docs/agents/cloudflare-cli.md`.

### UI design
Before changing any screen under `web/`: the "ledger paper" (帳本紙) design system, the 402×874 browser check, and when the design system or the audit needs updating. See `docs/agents/ui-changes.md`.

### MyGO
Before writing iPhone or Windows app code, using a MyGO API for the first time, or upgrading MyGO: where to read MyGO, the project's patterns, the known deviations and the local patch. See `docs/agents/mygo.md`. The user's iPhone guide is `docs/iphone.md`.

### App design
Before changing any iPhone or Windows app screen: the reference screens (PWA page and design draft), the development-period look, the components and the styles to avoid. See `DESIGN.md`.

### Production checks
Before changing sign-in, the service worker, the API client, or the iPhone home-screen layout: what the local preview cannot show and how to check it after deploying. See `docs/agents/production-checks.md`.

### Issue tracker
Issues are tracked in GitHub Issues (JayWu07291/kuramai) via the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels
Default labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs
Single-context: one `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
