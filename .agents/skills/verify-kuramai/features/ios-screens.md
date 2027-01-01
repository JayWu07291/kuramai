# iPhone app screens and visual flows

iPhone screen verification renders real MyGo views and multi-frame transitions from `app/ios` to PNG files and executes real user tap/type/scroll flows in `ui.NewTester` so layout, typography, contrast, motion, and state transitions can be checked against `DESIGN.md`.

## Sub-features

- `ios-home` renders Home ledger, empty month, error state, budget ring toggle, month picker, calendar view, and search bar.
- `ios-entry` renders the quick-entry calculator, expense/income/transfer tabs, date dialog, tag sheet, and payment picker.
- `ios-stats-budget` renders Stats donut/bars, income/balance tabs, category drilldown, merchants list, custom range sheet, and budget setup.
- `ios-accounts-recurring` renders Accounts list, account forms, cash count (`盤點`), investment sell (`賣出`), and recurring rule management (`定期交易`).
- `ios-sync-themes` renders Sync views (unpaired, paired, snapshots, divergence, unknown state, offline/auth banners) and Theme picker/editor.
- `ios-motion` renders 5-frame motion strips (`motion-*.png`) for tab switches, sheet/page pushes, and control transitions.

## How to get to it (user POV)

- On a physical iPhone, open `Kuramai` or `Kuramai 測試` installed via SideStore, or invoke URL scheme `kuramai-test://new?amount=120&item=拉麵&account=現金&method=cash`.
- On a Linux/Windows development machine, render any screen or motion strip with `KURAMAI_SCREENS=<dir> go test ./app/ios -run TestScreenCheck[/<subtest>]` and run targeted interaction tests with `go test ./app/ios -run <TestName>`.

## Driving it with verify-kuramai.sh

Preconditions:

- Launched with `verify-kuramai.sh launch --run-id "$RUN_ID"` (creates `$RUN_DIR` and `$EVIDENCE_DIR`).
- On Linux, Pango/fontconfig libraries and CJK fonts (`libpangocairo`, `fonts-wqy-microhei` or equivalent) are installed so MyGo renders Traditional Chinese text cleanly.
- Read `DESIGN.md` before judging rendered screenshots.

- **Render a single screen still.** Render the populated Home ledger view. Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh screens --run-dir "$RUN_DIR" --pattern "home-ledger"`. Exit code is `0`; `SCREENS_OK count=1` is printed and `$EVIDENCE_DIR/screens/home-ledger.png` is created.
- **Render a 5-frame motion strip.** Render the Home-to-entry transition strip. Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh screens --run-dir "$RUN_DIR" --pattern "entry-opens"`. Exit code is `0`; `$EVIDENCE_DIR/screens/motion-entry-opens.png` is created with 5 frames separated by gray dividers.
- **Render the full screen suite (required whenever `app/ios` screens change).** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh screens --run-dir "$RUN_DIR"`. Exit code is `0`; all stills and `motion-*.png` files are written to `$EVIDENCE_DIR/screens/` and the test log is saved to `$EVIDENCE_DIR/screens-test.log`.
- **Inspect screenshots visually.** Open the generated PNGs under `$EVIDENCE_DIR/screens/` (for example with `read_file` on the PNG path) and check layout alignment, clipping, contrast, Traditional Chinese glyph rendering, and motion progression against `DESIGN.md`.
- **Run targeted `ui.NewTester` interaction proof.** For a specific UI flow (such as entry, home browse, or sync), run `go test -v ./app/ios -run "TestEntry|TestHome"` and save output to `$EVIDENCE_DIR/ios-interaction.log`. Exit code is `0` with no untracked signal reads or static effects.
- **Check the edit page of a settled foreign expense.** No still covers this state, so run `go test -v ./app/ios -run TestEditingASettledForeignExpenseKeepsItsActualAmountUntilTheDateChanges`. Exit code is `0`; the edit page shows the actual TWD amount with `已核銷`, keeps it when only the note changes, and returns to `估算` after the date changes.

## Gotchas

- `TestScreenCheck` skips automatically if `KURAMAI_SCREENS` is unset; always invoke via `verify-kuramai.sh screens` or set `KURAMAI_SCREENS` explicitly.
- On Windows, `KURAMAI_SCREENS` must be a Windows path (`C:\...`), not a POSIX `/tmp/...` path (`checkScreensDir` rejects POSIX paths on Windows).
- `TestScreenCheck` runs with headless software rendering, `fakePlatform`, and `MemoryCredStore`. Physical iPhone behaviors (iOS Keychain, live camera QR scanner, iOS Shortcuts URL scheme `kuramai-test://new`, and SideStore signing) are NOT covered by headless renders — report them as unverified unless tested on a real device.
- Never dispatch `gh workflow run ios.yml --ref <branch> -f publish=true` without explicit user permission.
