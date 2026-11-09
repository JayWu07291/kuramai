## Git commits
Use Conventional Commits for all commits:
<type>(<optional scope>): <description>
<body>
Always include a body explaining what changed and why.

## Issue workflow
Work lands on `main` only through a PR; a ruleset blocks direct pushes and requires the `check` and `closes-issue` checks.

A PR is one coherent change set. One issue is one PR, its steps kept as separate commits. Small related fixes may share a PR that closes each issue (`Closes #71, Closes #72`). Edits to agent docs (`CLAUDE.md`, `CODING_STANDARDS.md`, `docs/agents/`) ride on the PR in progress. Split an issue into `Part of #N` PRs only when a human step sits between them (a `ready-for-human` issue, a deploy the user must try on the iPhone); the last PR says `Closes #N`.

1. Start: `git switch main && git pull --prune`, delete merged branches (`git branch --format '%(refname:short) %(upstream:track)' | awk '$2=="[gone]"{print $1}' | xargs -r git branch -d`), and check `gh pr list --author @me` for a PR whose CI failed. Branch as `<type>/<issue-number>-<short-slug>` (e.g. `feat/12-entry-tags`), or `<type>/<short-slug>` for work without an issue.
2. Finish: write the PR title and body with the `/pr` skill (body has `Closes #<issue-number>`), then `git push -u origin <branch> && gh pr create --title "…" --body-file <file> && gh pr merge --auto --merge`. GitHub merges once CI passes and deletes the remote branch; do not wait for it.

## Language
- Respond to the user and write documentation in Traditional Chinese (zh-TW).
- Preserve English for code, identifiers, commands, and technical terms where appropriate.

## UI design
Before changing any screen under `web/`, read `docs/agents/ui-changes.md`: the "ledger paper" (帳本紙) design system, the browser check at 402×874, and when the design system or the audit needs updating.

Before changing sign-in, the service worker, or the API client, read `docs/agents/production-checks.md`: what the local preview cannot show and how to check it after deploying.

## Agent skills

### Issue tracker

Issues are tracked in GitHub Issues (JayWu07291/kuramai) via the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

Default labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
