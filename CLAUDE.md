## Git commits
Use Conventional Commits for all commits:
<type>(<optional scope>): <description>
<body>
Always include a body explaining what changed and why.

## Language
- Respond to the user and write documentation in Traditional Chinese (zh-TW).
- Preserve English for code, identifiers, commands, and technical terms where appropriate.

## UI design
The PWA follows the "ledger paper" (帳本紙) design language. Before changing any screen under `web/`, read:
- `docs/design/entry-page.md`: the entry page spec (fixed-height panel, amount box states, summary row, keypad).
- `docs/design/home-page.md`: the home page spec (balance card hierarchy, donut, day cards, amount roles).
- `web/README.md`, section 「設計語言：帳本紙」: theme variables, no borders, one solid primary, type scale, tap targets.
- `docs/design/options/02-ledger-paper/DESIGN.md`: colors, radii, components.
- `docs/adr/0005-squircle-clip-path.md`: smooth corners via `@/components/squircle`, and why rings are drawn with `SquircleRing`.

The local branch `prototype/entry-page-v2` (`/new?variant=A` in dev mode) is the reference for entry page interactions.

After changing a screen, open it in the browser at 402×874 (iPhone 18 Pro) and check it, not just the tests:
- The bottom panel keeps the same height through every interaction (switching category, tabs, currency, typing an expression, adding tags).
- Font sizes are only 12/14/16/22/28, weights only 400/600, and text contrast is at least 4.5:1.
- Smooth corners and inner rings render correctly, and tap targets are at least 44px tall.

## Agent skills

### Issue tracker

Issues are tracked in GitHub Issues (JayWu07291/Ledger) via the `gh` CLI. See `docs/agents/issue-tracker.md`.

### Triage labels

Default labels: `needs-triage`, `needs-info`, `ready-for-agent`, `ready-for-human`, `wontfix`. See `docs/agents/triage-labels.md`.

### Domain docs

Single-context: one `GLOSSARY.md` and `docs/adr/` at the repo root. See `docs/agents/domain.md`.
