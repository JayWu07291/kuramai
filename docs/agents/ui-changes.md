# UI changes

The PWA follows the "ledger paper" (帳本紙) design language. The design system on Claude Design (https://claude.ai/artifact/QGDPoYMp9TDNWiGEaYJjsw) holds the visual rules: colors, type scale, spacing, radii, states, and the layout of each screen. Behaviour (what a field accepts, sort order, offline and server rules) lives in `GLOSSARY.md`, the issue, and the tests, not in the design system.

## Before changing a screen

Read with the Artifact tool (`action: "read"`, `paths`):
- `project/README.md`: the principles and visual foundations.
- `project/components/<Comp>/README.md` only for the component or screen whose layout you change. The screen layouts are `EntryPanel` and `Keypad` (entry page), `BalanceCard` and `TransactionRow` (home), `AccountRow` (accounts), `CategoryRow` (categories), `ConflictDrawer`.

Exact token values are in `web/src/styles.css`. For smooth corners use `@/components/squircle` and draw rings with `SquircleRing` (`docs/adr/0005-squircle-clip-path.md`). If you cannot reach the artifact, stop and ask instead of implementing from memory.

## After changing a screen

1. **Tests**: `web/src/theme.test.ts` (colors) and `web/src/design.test.ts` (type scale, weights, paper components) enforce part of the rules. Keep them passing; do not loosen them to get a change through.
2. **Browser check** at 402×874, following `docs/agents/browser-verification.md`. `window.__ledgerCheck()` must return empty `fontSizes`, `fontWeights`, `contrast` and `tapTargets` in both light and dark, and on the entry page `__ledgerCheck.steps([...])` must return one panel height across every interaction the change touches.
3. **Design system**: update it in the same PR only when the change adds or changes a visual rule, a component, or a screen's layout, following `docs/agents/design-system.md`. A new field or rule that reuses existing patterns needs no update. Say in the PR which files changed, or that none needed to.
4. **Audit**: run the `/refactoring-ui` audit only for a new screen, a new component, or a layout redesign: call the Skill tool with `refactoring-ui:refactoring-ui` (Workflow D; the plugin loads even when the session's skill list leaves it out) at 402×874, and fix all P0 and P1 findings before opening the PR. If a finding conflicts with a documented design decision, keep the decision and say so in the PR.
