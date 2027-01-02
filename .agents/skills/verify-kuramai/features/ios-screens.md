# iPhone app screens and visual flows

iPhone screen verification renders real MyGo views and multi-frame transitions from `app/ios` to PNG files and executes real user tap/type/scroll flows in `ui.NewTester` so layout, typography, contrast, motion, and state transitions can be checked against `DESIGN.md`. The live headless app proves something else: that a journey works and what it saves to the ledger.

## Sub-features

- `ios-home` renders Home ledger, empty month, error state, budget ring toggle, month picker, calendar view, and search bar.
- `ios-entry` renders the quick-entry calculator, expense/income/transfer tabs, transaction edit/delete, settled foreign expense (`已核銷` vs `估算`), foreign e-pay actual TWD (`實際扣款 NT$`), currency wheel, date dialog, tag sheet, merchant search and reactive quick-fill preview (`entry-merchant-page`, `entry-merchant-page-fills` showing `帶入：...` and `保留已選欄位`), frequent-item picker, and payment picker.
- `ios-categories-tags` renders `類別和標籤` management for expense/income categories and subcategories, merchants, and tags (`categories-expense`, `categories-income`, `categories-merchants`, `categories-tags`, `categories-push`, `categories-tab-switch`).
- `ios-stats-budget` renders Stats donut/bars, income/balance tabs, category drilldown, merchants list, custom range sheet, and budget setup.
- `ios-accounts-recurring` renders Accounts list, account detail and settings, archived accounts, account forms, opening balance, cash count (`盤點`), investment sell (`賣出`), and recurring rule management (`定期交易`).
- `ios-settings` renders the Settings tab (`settings`, `settings-unknown`).
- `ios-sync-themes` renders Sync views (unpaired, paired, camera QR scanner, clipboard paste sheet, unpair confirmation, snapshots, old-key snapshot recovery, divergence, unknown state, offline/auth banners, SideStore update prompt) and Theme picker/editor.
- `ios-live` runs the compiled app headless on the run's own ledger and drives it by element key, from a tap to the saved transaction.
- `ios-motion` renders 5-frame motion strips (`motion-*.png`) for tab switches, sheet/page pushes, and control transitions.

## How to get to it (user POV)

- On a physical iPhone, open `Kuramai` or `Kuramai 測試` installed via SideStore, or invoke URL schemes `kuramai://new` / `kuramai-test://new` (for example `kuramai-test://new?kind=expense&amount=120&item=拉麵&account=現金&method=cash`).
- On a Linux/Windows development machine, render any screen or motion strip with `KURAMAI_SCREENS=<dir> go test ./app/ios -run TestScreenCheck[/<subtest>]` and run targeted interaction/reactivity tests with `go test ./app/ios -run <TestName>`.
- On a Linux development machine, run the live app with `verify-kuramai.sh gui-start` and act on it with `gui-drive`. Nobody has run this on macOS or Windows yet.

## Driving it with verify-kuramai.sh

Preconditions:

- Launched with `verify-kuramai.sh launch --run-id "$RUN_ID"` (creates `$RUN_DIR` and `$EVIDENCE_DIR`).
- On Linux, `fc-list` (fontconfig) is installed. When `KURAMAI_SCREENS` is set, `FONTCONFIG_FILE` is unset, and `fc-list :lang=zh` is empty, `TestMain` (`app/ios/screens_font_test.go`) automatically loads Noto CJK fonts from the Go module cache (`github.com/go-text/typesetting-utils`). If `fc-list :lang=zh` is still empty, `TestScreenCheck` fails immediately rather than emitting blank Chinese text.
- Read `DESIGN.md` before judging rendered screenshots.

- **Render a single screen still.** Render the populated Home ledger view. Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh screens --run-dir "$RUN_DIR" --pattern "home-ledger"`. Exit code is `0`; `$EVIDENCE_DIR/screens/home-ledger.png` is created and `SCREENS_OK count=<N>` prints the total PNG count in `$EVIDENCE_DIR/screens/` (`1` on an empty screens directory).
- **Render a 5-frame motion strip.** Render the Home-to-entry transition strip. Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh screens --run-dir "$RUN_DIR" --pattern "entry-opens"`. Exit code is `0`; `$EVIDENCE_DIR/screens/motion-entry-opens.png` is created with 5 frames separated by gray dividers.
- **Render the merchant quick-fill preview stills.** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh screens --run-dir "$RUN_DIR" --pattern "entry-merchant-page"`. Exit code is `0`; both `$EVIDENCE_DIR/screens/entry-merchant-page.png` (`帶入：...`) and `$EVIDENCE_DIR/screens/entry-merchant-page-fills.png` (partial `帶入：...` and `保留已選欄位`) are written.
- **Render the full screen suite (required whenever `app/ios` screens change).** Run `.agents/skills/verify-kuramai/scripts/verify-kuramai.sh screens --run-dir "$RUN_DIR"`. Exit code is `0`; all stills and `motion-*.png` files are written to `$EVIDENCE_DIR/screens/` and the test log is saved to `$EVIDENCE_DIR/screens-test.log`.
- **Save a transaction in the live app and read it back with the CLI.** Launch with `--seed`, run `"$V" gui-start --run-dir "$RUN_DIR"`, then run the block below. `gui-save` prints Home with the new month balance, and `tx list` returns the same transaction, so the last line exits `0`. `$EVIDENCE_DIR/gui/saved.png` shows the row on Home.

  ```bash
  g() { "$V" gui-drive --run-dir "$RUN_DIR" --label "$1" -- "${@:2}"; }
  g gui-open press --settle key=tab-entry
  g gui-lunch press --settle key=lunch
  g gui-1 press --settle key=calc-1
  g gui-2 press --settle key=calc-2
  g gui-0 press --settle key=calc-0
  g gui-save press --settle key=entry-save
  g gui-gone wait --gone key=entry-layer
  g gui-shot screenshot saved.png
  "$V" drive --run-dir "$RUN_DIR" --label gui-tx -- tx list --env test --json --limit 1
  jq -e '.data.transactions[0] | .item == "午餐" and .orig_amount_milli == 120000' "$EVIDENCE_DIR/gui-tx.json"
  ```

- **Inspect `screens` PNGs against `DESIGN.md`.** Open the generated PNGs under `$EVIDENCE_DIR/screens/` (for example with `read_file` on the PNG path) and check layout alignment, clipping, contrast, Traditional Chinese glyph rendering, and motion progression.
- **Inspect live screenshots for state.** Open the PNGs under `$EVIDENCE_DIR/gui/` and check that the journey reached the expected page and that it shows the expected data. Do not judge layout from them: the live window is 800x600, not the size of an iPhone.
- **Run reactivity, shortcut, and entry quick-fill interaction proof.** Run `go test -v ./app/ios -run "TestViewsHaveNoUntrackedOrStaticEffects|TestRecurringPagesHaveNoUntrackedOrStaticEffects|TestSyncPagesHaveCleanReactivity|TestAShortcutURLOpensTheEntry|TestTheMerchantPageSaysOnlyWhatIsStillFilled|TestChoosingAMerchantKeepsTheChosenFields|TestChoosingNoMerchantRestoresWhatTheMerchantFilled|TestLeavingAFrequentItemRestoresThePaymentAndTheAmount|TestArchivingAnAccountUpdatesTheOpenMerchantPage|TestADeletedTransactionHiddenByAFrequentItemIsNeverRecordedAgain"` and save output to `$EVIDENCE_DIR/ios-interaction.log`. Exit code is `0`, proving clean signal reactivity, shortcut URL entry opening, layered quick-fill protection and lossless revert, reactive merchant previews, and deleted-transaction exclusion across ledger changes.
- **Check the edit page of a settled foreign expense.** No still covers this state, so run `go test -v ./app/ios -run TestEditingASettledForeignExpenseKeepsItsActualAmountUntilTheDateChanges`. Exit code is `0`; the edit page shows the actual TWD amount with `已核銷`, keeps it when only the note changes, and returns to `估算` after the date changes.

## Gotchas

- `TestScreenCheck` skips automatically if `KURAMAI_SCREENS` is unset; always invoke via `verify-kuramai.sh screens` or set `KURAMAI_SCREENS` explicitly.
- `--pattern` is an unanchored subtest regex: `--pattern "home-calendar"` matches both a still (`home-calendar.png`) and a motion strip (`motion-home-calendar.png`), and `--pattern "entry-merchant-page"` matches both `entry-merchant-page.png` and `entry-merchant-page-fills.png` (use `entry-merchant-page$` for a single still).
- On Linux, `TestMain` skips auto-configuring CJK fonts if `FONTCONFIG_FILE` is already set in the environment; if that custom config lacks CJK fonts, `TestScreenCheck` fails immediately with `fc-list :lang=zh` empty.
- On Windows, `KURAMAI_SCREENS` must be a Windows path (`C:\...`), not a POSIX `/tmp/...` path (`checkScreensDir` rejects POSIX paths on Windows).
- `TestScreenCheck` and `ui.NewTester` run with headless software rendering, `fakePlatform`, and `MemoryCredStore`. `TestAShortcutURLOpensTheEntry` verifies URL parsing headlessly, while physical iPhone behaviors (iOS Keychain, live camera QR scanner, OS-level Shortcuts / `OnOpenURL` delivery for `kuramai://new` and `kuramai-test://new`, native bridges such as `PickColor`/`ExcludeFromBackup`/`BeginBackgroundTask`/`OpenExternal`/`Haptic`, and SideStore signing) are NOT covered by headless runs — report them as unverified unless tested on a real device.
- The live app (`gui-start`) uses the real date of the machine. On a seeded ledger it posts due recurring transactions as it starts, which raises `ledger_version`, and Home opens on the current month, which can be empty.
- The live app does not notice a CLI write until its screen loads again. Switch tabs before reading it.
- If `gui-stop` or `cleanup` refuses to signal a PID, that live process does not match `$RUN_DIR/gui.meta`. Usually the GUI died and the system gave its PID to another process. First make sure that the GUI is gone: `ps -eo pid,lstart,args` must list no process that runs `$RUN_DIR/bin/kuramai-ios-e2e`. Only then remove `$RUN_DIR/gui.pid` and `$RUN_DIR/gui.meta` and run the command again. Never kill the refused PID.
- Never dispatch `gh workflow run ios.yml --ref <branch> -f publish=true` without explicit user permission.
