## Language
- Write to the user in Traditional Chinese (zh-TW). Write issues, PR bodies, commit messages, `GLOSSARY.md` and ADRs in zh-TW by the `ste-zht` sentence rules R1–R17, with the structure from the `pr` skill for PR bodies and the `domain-modeling` skill for `GLOSSARY.md` and ADRs. Keep code, identifiers, commands and technical terms in English.
- Write agent docs (`AGENTS.md`, `CODING_STANDARDS.md`, `docs/agents/`) in English, by the `writing-for-agents` skill.
- Commits follow Conventional Commits: English type and scope, zh-TW subject and body, e.g. `feat(screen): 首頁頁首的月支出改用貨幣符號格式`. The body says what changed and why.

## Python
Run Python through uv (`uv add`, `uv run pytest`), never conda.

## Done, continue, stop
- **Done**: tests green, review has no open findings, the screen check passes when a screen changed, the PR is open.
- **Continue** while the next step needs no input from the user. Put the status and the next action in the same message.
- **Stop and ask** when the same error survives 3 fixes, a decision belongs to the user, or review round 3 still has findings. Also stop and ask before deleting data (a reset of the local or test D1 does not count), force-pushing, changing anything outside the repo, applying a D1 migration, or deploying to production by hand.

## Agents
This file is the one rule file for every agent. Claude Code and Antigravity both read it directly; the repo has no `CLAUDE.md`.

- Project skills live in `.agents/skills/<name>/`. Claude Code reads only `.claude/skills/`, a git-tracked symlink to `../.agents/skills` (`test/skills.test.ts` checks it). Edit `.agents/skills/` only. A skill with `disable-model-invocation: true` is missing from the agent's skill list in both agents, but its `/` command works.
- The other skills these docs name (`tdd`, `code-review`, `pr`, `ste-zht`, `writing-for-agents`, `domain-modeling` and the rest) are the user's own, installed per agent. An agent without one follows the doc's own steps and says in the report which skill it lacked.
- Antigravity truncates a rule file after 24,000 bytes, and reads no `AGENTS.md` in subfolders. Keep this file under that size, and put rules here or in the topic docs below, never in a subfolder's `AGENTS.md`.

## Topics

### Workflow
One issue, one PR: how a spec splits into tickets, where a session ends, branching, worktrees, TDD, review, merging, high-risk changes and the end-of-session report. See `docs/agents/workflow.md`.

### Testing
Before writing a test: the seams (Go rules package, Worker API, sync and login packages, screen state), their fakes, the JSON examples in `api-examples/`, and what makes a good test. See `docs/agents/testing.md`.

### Cloudflare
The Worker (`api/`): environments, `--mode`, local run, seed reset, deploying, migrations, rollback and R2. See `docs/agents/cloudflare-cli.md`. Before handling a `cf` upgrade PR, also read `docs/agents/cf-upgrade.md`. For general `cf` and Wrangler usage, use the `cf-cli` and `wrangler` skills or the Cloudflare MCP `docs` tool.

### Guard hook
Before changing the Cloudflare guard hook, or when it asks about a command: what it guards and how Claude Code and Antigravity run it. See `docs/agents/guard-hook.md`.

### MyGO
Before writing iPhone or Windows app code or using a MyGO API for the first time: where to read MyGO, the project's patterns and the known deviations. See `docs/agents/mygo.md`. Before upgrading MyGO or changing the local patch, also read `docs/agents/mygo-patch.md`. The user's iPhone guide is `docs/iphone.md`.

### App design
Before changing any iPhone or Windows app screen: the reference screens (the current iPhone app), the development-period look, the components and the styles to avoid. See `DESIGN.md`.

### Design board
Before a design ticket on the Claude Design board: its files, what to read, how to change and publish, and when to check the screens. See `docs/agents/design-board.md`.

### Production checks
Before changing sign-in (`auth/`, the URL scheme or Access): what the local run cannot show and how to check it after deploying. See `docs/agents/production-checks.md`.

### CI runner
Only when maintaining the self-hosted runners (offline runners, packages, cleanup): see `.github/runner/README.md`.

### Issue tracker
Issues are tracked in GitHub Issues (JayWu07291/kuramai) via the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels
Default labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs
Single-context: one `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
