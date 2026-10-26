## Git commits
Use Conventional Commits for all commits:
<type>(<optional scope>): <description>
<body>
Always include a body explaining what changed and why.

## Issue workflow
Every issue is implemented on its own branch and lands on `main` through a PR. Never commit issue work directly to `main`.
1. Start from an up-to-date `main` (`git switch main && git pull`), then create a branch named `<type>/<issue-number>-<short-slug>`, e.g. `feat/12-entry-tags`.
2. Commit on that branch, push it with `git push -u origin <branch>`, and open a PR with `gh pr create`. Write the PR title and body with the `/pr` skill, and make sure the body contains `Closes #<issue-number>`. A PR that finishes only part of the issue (e.g. a `ready-for-human` issue whose tooling lands before the human runs it) says `Part of #<issue-number>` instead, keeping the issue open; the last PR says `Closes`.
3. Wait for the `CI` check (`.github/workflows/ci.yml`: typecheck and tests) by running `gh pr checks <pr> --watch` in the background (one wait, no polling loop). Once it passes, merge with `gh pr merge <pr> --merge`.
4. Confirm the merge: `gh pr view <pr> --json state,mergedAt` must show `"state":"MERGED"`. Do not delete anything until it does.
5. Clean up: delete the remote branch (`git push origin --delete <branch>`, skip if GitHub already removed it), then `git switch main && git pull && git branch -d <branch>`.

## Language
- Respond to the user and write documentation in Traditional Chinese (zh-TW).
- Preserve English for code, identifiers, commands, and technical terms where appropriate.

## UI design
Before changing any screen under `web/`, read `docs/agents/ui-changes.md`: the "ledger paper" (帳本紙) design system, the browser check at 402×874, and when the design system or the audit needs updating.

## Agent skills

### Issue tracker

Issues are tracked in GitHub Issues (JayWu07291/Ledger) via the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

Default labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
