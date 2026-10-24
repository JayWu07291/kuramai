## Git commits
Use Conventional Commits for all commits:
<type>(<optional scope>): <description>
<body>
Always include a body explaining what changed and why.

## Issue workflow
Every issue is implemented on its own branch and lands on `main` through a PR. Never commit issue work directly to `main`.
1. Start from an up-to-date `main` (`git switch main && git pull`), then create a branch named `<type>/<issue-number>-<short-slug>`, e.g. `feat/12-entry-tags`.
2. Commit on that branch, push it with `git push -u origin <branch>`, and open a PR with `gh pr create`. Write the PR title and body with the `/pr` skill, and make sure the body contains `Closes #<issue-number>`.
3. Wait for the `CI` check (`.github/workflows/ci.yml`: typecheck and tests) with `gh pr checks <pr> --watch`. Once it passes, merge with `gh pr merge <pr> --merge`.
4. Confirm the merge: `gh pr view <pr> --json state,mergedAt` must show `"state":"MERGED"`. Do not delete anything until it does.
5. Clean up: delete the remote branch (`git push origin --delete <branch>`, skip if GitHub already removed it), then `git switch main && git pull && git branch -d <branch>`.

## Language
- Respond to the user and write documentation in Traditional Chinese (zh-TW).
- Preserve English for code, identifiers, commands, and technical terms where appropriate.

## UI design
The PWA follows the "ledger paper" (帳本紙) design language. The single source of truth for design rules is the "Ledger" design system on Claude Design: https://claude.ai/artifact/QGDPoYMp9TDNWiGEaYJjsw. The repo keeps no separate design docs.

Before changing any screen under `web/`, read the design system with the Artifact tool (`action: "read"`, `paths`):
- `project/README.md`: principles, colors, type scale, spacing, radii, states, and the layout of each page.
- `project/components/<Comp>/README.md` for every component and showcase card the screen uses. The showcase cards are the page specs: `EntryPanel` and `Keypad` (entry page), `BalanceCard` and `TransactionRow` (home page), `AccountRow` (accounts page), `ConflictDrawer`.
- `project/tokens.json` when you need exact token values; they match `web/src/styles.css`.

Also read `docs/adr/0005-squircle-clip-path.md` for smooth corners via `@/components/squircle` and why rings are drawn with `SquircleRing`. The local branch `prototype/entry-page-v2` (`/new?variant=A` in dev mode) is the reference for entry page interactions.

When a ticket changes how a screen looks, update the matching design system files in the same PR: edit them, publish to the same artifact URL with `files`, then publish `project/design-system.json` with a new `lastChange` (`via` naming the branch or commit). Say in the PR which design system files changed. If you cannot reach the artifact, stop and ask instead of implementing from memory.

`web/src/theme.test.ts` (colors) and `web/src/design.test.ts` (type scale, font weights, pages built from `@/components/paper`) enforce part of these rules. Keep them passing; do not loosen them to get a change through.

After changing a screen, open it in the browser at 402×874 (iPhone 18 Pro) and check it, not just the tests. Preview with `npm run dev` (API on 8787) plus `npm run dev:web` (Vite with hot reload, proxies `/api` to 8787) and open the Vite URL. `npm run dev` alone serves a built copy with the PWA service worker, which keeps serving the old build after every change. Check:
- The bottom panel keeps the same height through every interaction (switching category, tabs, currency, typing an expression, adding tags).
- Font sizes are only 12/14/16/22/28, weights only 400/600, and text contrast is at least 4.5:1.
- Smooth corners and inner rings render correctly, and tap targets are at least 44px tall.

Then audit every screen you changed at 402×874 and fix all P0 and P1 findings before opening the PR. Use the `/refactoring-ui` skill when it is installed; otherwise audit by hand against the design system README's 設計原則 and the checks above. Either way, say in the PR how you audited. If a finding conflicts with a documented design decision, keep the decision and say so in the PR.

## Agent skills

### Issue tracker

Issues are tracked in GitHub Issues (JayWu07291/Ledger) via the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

Default labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
