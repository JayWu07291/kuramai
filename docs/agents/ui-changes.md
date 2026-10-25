# UI changes

The PWA follows the "ledger paper" (帳本紙) design language. The single source of truth for design rules is the "Ledger" design system on Claude Design: https://claude.ai/artifact/QGDPoYMp9TDNWiGEaYJjsw. The repo keeps no separate design docs.

Before changing any screen under `web/`, read the design system with the Artifact tool (`action: "read"`, `paths`):
- `project/README.md`: principles, colors, type scale, spacing, radii, states, and the layout of each page.
- `project/components/<Comp>/README.md` for every component and showcase card the screen uses. The showcase cards are the page specs: `EntryPanel` and `Keypad` (entry page), `BalanceCard` and `TransactionRow` (home page), `AccountRow` (accounts page), `CategoryRow` (categories page), `ConflictDrawer`.
- `project/tokens.json` when you need exact token values; they match `web/src/styles.css`.

Also read `docs/adr/0005-squircle-clip-path.md` for smooth corners via `@/components/squircle` and why rings are drawn with `SquircleRing`. The local branch `prototype/entry-page-v2` (`/new?variant=A` in dev mode) is the reference for entry page interactions.

When a ticket changes how a screen looks, update the matching design system files in the same PR, following `docs/agents/design-system.md`. Say in the PR which design system files changed. If you cannot reach the artifact, stop and ask instead of implementing from memory.

`web/src/theme.test.ts` (colors) and `web/src/design.test.ts` (type scale, font weights, pages built from `@/components/paper`) enforce part of these rules. Keep them passing; do not loosen them to get a change through.

After changing a screen, open it in the browser at 402×874 (iPhone 18 Pro) and check it, not just the tests, following `docs/agents/browser-verification.md`. Preview with `npm run dev` (the API, needs `.dev.vars` copied from `.dev.vars.example`) plus `npm run dev:web` (Vite with hot reload, proxies `/api` to the API) and open the Vite URL; both pick a free port, see `browser-verification.md`. `npm run dev` alone serves a built copy with the PWA service worker, which keeps serving the old build after every change. Check:
- The bottom panel keeps the same height through every interaction (switching category, tabs, currency, typing an expression, adding tags).
- Font sizes are only 12/14/16/22/28, weights only 400/600, and text contrast is at least 4.5:1.
- Smooth corners and inner rings render correctly, and tap targets are at least 44px tall.

Then run the `/refactoring-ui:refactoring-ui` audit (Workflow D: call the Skill tool with `refactoring-ui:refactoring-ui`; the plugin is installed and loads even when the session's skill list leaves it out) on every screen you changed, at 402×874, and fix all P0 and P1 findings before opening the PR. If a finding conflicts with a documented design decision, keep the decision and say so in the PR.
