# MyGO

How to use MyGO in the iPhone and Windows apps. The rules come from #228 (8 rules), the local patch from #230, the build from #229. ADR-0014 records why the apps use upstream MyGO.

## Sources

- **Pinned source is the truth.** Read MyGO in the Go module cache at the version `go.mod` pins (`go list -m -f '{{.Dir}}' github.com/egoist/mygo`), and its `docs/`. For phones read `docs/mobile/`; for `ui` read `docs/ui/`, starting with `docs/ui/testing.md`.
- The website and `llms.txt` only help find a page. Read the page in the module cache.
- **Order of trust**: a device test beats the code, and the code beats the docs. When they disagree, add a Known deviation.
- Upstream is `egoist/mygo`, release tags only, never a `main` pseudo-version and never a fork. The CLI is pinned with `tool github.com/egoist/mygo/cmd/mygo` in the same `go.mod`: run it as `go tool mygo`.

## When to consult

You must read the pinned source:

- before using a MyGO API the apps do not use yet;
- when MyGO behaves other than you expected;
- in an issue that upgrades MyGO.

Never write a MyGO API from memory.

When upstream falls short, work around it in the project's code first. If you cannot, stop and ask the user. Do not fork MyGO. A fix that can only live inside MyGO goes in the local patch below, and only with the user's approval.

## Project patterns

One line per pattern. Detail goes in an ADR, never in a code comment (`CODING_STANDARDS.md`); screen components go in `DESIGN.md`.

- Layout: `app/ios/` is the iPhone app (`package main`, `mygo.json`, `resources/`, `icons/`): `layout.go`, `home.go`, `entry.go`, `accounts.go` and `categories.go` draw, `actions.go` runs background work. The shared packages are `auth/` (login package), `syncer/` (sync package) and `screen/` (screen state); they import neither `app/` nor MyGO, checked by `screen/imports_test.go` (#231 C).
- State: `screen.App` changes only on the main thread. Network work runs in a goroutine and hands its result back through `Window.Update` (`app.background`; `app.commit` for a settings change and `app.sendQueue` for a transaction, whose 60 seconds start when its turn comes).
- Opening a screen: the view calls the page's `NeedsRead`, shows the cache (read on the main thread), then reads in the background. Opening means a tab or month switch, the entry page opening, `App.OnActivate` (back from the background), or `Network.OnChanged` going from offline to online (`screen.App.CameOnline`). Not `App.OnDidBecomeActive`: iOS sends it at launch and after Control Center too (`internal/mobile/ios/Sources/MyGoHost/App.swift`, `sceneDidBecomeActive`), so the app read everything twice (#234, slow loading on the iPhone). `OnChanged` also reports changes of `Metered`. A read is never skipped because `Network.Status` says offline: it fails at once without a route, and `Status` may not know yet right after launch.
- Coming back to the front, coming online and 「重新讀取」 call `Sync.ExpireCache` first, so the whole screen is read again (ADR-0027).
- Offline queue: `WhenReady` opens `syncer.OpenQueue(PathUserData)` (an unreadable file falls back to a queue in memory, logged) and gives it to `screen.App.UseQueue` and `KeepPreferences`. Every transaction is sent through `app.sendQueue` (`App.SendQueued`, then `Sync.SendQueue` in a goroutine, each result back through `Window.Update` to `app.entrySent`), never `Sync.Send` directly. Like a read, it is never skipped because the app thinks it is offline: `Network.Status` may say offline right after launch with no `OnChanged` to follow, and a send without a route fails after `Sync.Send`'s 3 retries (about 7 seconds, 送出中 meanwhile) and puts the item back to 排隊中. `app.connected` sends the queue and runs `Sync.FillEstimates` at launch, `OnActivate`, coming online and after a login; a fill that filled any expires the cache and reopens the pages.
- Closing a screen from a click inside its own view: pass the content down as an argument (`entryView`), because the rest of that frame still draws after `screen.App` drops it.
- A page above the tab bar is `FillWidth().Grow(1).Basis(0).MinHeight(0)`, not `Fill()`: a nested `Fill()` column keeps its content's height, so a long list pushes the tab bar off the window.
- Text fields, chips, dates and the calculator: copy how `app/ios/entry.go` and `app/ios/calculator.go` write them. Read MyGO's own docs only in the cases under When to consult.
- Bottom Sheet: `bottomSheet` in `app/ios/sheet.go`, built in `ui.Overlay`. An overlay lays out in the whole window, not inside the safe area, so the sheet pads its bottom with `Context.SafeArea` (the keyboard included) and caps its height below the top inset. Not `ui.Modal`: it centres its panel.
- A wheel picker: `ui.Scroll` with `TrackScroll`, `ScrollSnap(ui.SnapMandatory)`, rows of one height with `SnapAlign(ui.Center)`, and padding of 2 rows above and below; the chosen row is `round(Y / row height)` while `ScrollState.Scrolling()` is false (`currencyDialog` in `app/ios/entry_dialogs.go`).
- Asking before an action: `ui.Modal` with our own 44-high buttons (`deleteDialog` in `app/ios/entry.go`), the safe choice first and with `AutoFocus`. `ui.AlertDialog`'s buttons are about 32 high, and it focuses the last one, which by convention is the action.
- A question over a Bottom Sheet: the sheet's close does nothing while the `ui.Modal` is open (`countDeleteDialog` in `app/ios/accounts.go`). A tap on the modal is outside the sheet's panel, so `PressedOutside` would close the sheet under it.
- Input labels: `ui.Text` plus `LabelledBy` on the control, so `ui.NewTester` finds one element by that name and a tap on the label focuses the control.
- Files: `mygo.App.Path` gives `PathCache` (screen cache) and `PathUserData` (`preferences.json`), called in `WhenReady`. Write files with `syncer.WriteFile` (temp file, fsync, rename).
- URLs: `OnOpenURL` is registered before `Run`, so a cold launch by the callback URL still delivers it; it buffers URLs that arrive before the window, and dispatches by host (`oauth` → `auth.Client.HandleCallback`, `new` → `screen.App.OpenShortcut`).
- Stale callbacks: an `oauth` callback while `PhaseReady` is stale (login tapped twice). Its `state` cannot match, so `openURL` drops it.
- Secrets: `mygo.Secrets` works from any goroutine, also before `Run`; `app/ios/actions.go` maps `mygo.ErrSecretNotFound` to `auth.ErrNoSecret`. The login session is about 300 bytes (#135), well under `mygo.MaxSecretSize` (2560).
- Build-time values: the build number, the Worker URL and the URL scheme reach `package main` through `MYGO_LDFLAGS` (`-X main.buildNumber=…`, `-X main.workerURL=…`, `-X main.urlScheme=…`). MyGO has no API for `CFBundleVersion`; `mygo.App.Version()` returns `CFBundleShortVersionString`. Without them (a local build) the build number is `dev` and the app talks to the test Worker, never production.
- Version numbers: SideStore 0.6.4 offers an update only when `major.minor.patch` grows; it ignores the build number (`InstalledApp.hasUpdate`; #232 saw no update from `0.1.0` build 1 to `0.1.0` build 2). So 「測試」 builds as `<major>.<minor>.<run number>` from `mygo.json`'s `version`, and 「正式」 tags must raise the version.
- Never hard-code the bundle ID: SideStore appends `.` and the team ID (for Keychain and App Group names too).
- `mygo.json` `name` is ASCII; the Chinese home-screen name lives in `resources/zh-Hant.lproj/InfoPlist.strings` (#229). CI rewrites both per app in `.github/workflows/ios.yml` (step 「寫入 APP 的設定」).
- Screen layout is tested with `ui.NewTester` in `go test`, screen data and actions in `screen` (seam rules in `docs/agents/testing.md`). These tests must not depend on the local patch: `go test ./...` runs on unpatched MyGO.
- An app plugin that needs an entitlement needs the same key in the fake profile's `Entitlements` (`app/ios/make-fake-signing.sh`): upstream's `signingEntitlements` checks it.

## Known deviations

Only confirmed behaviour. Each entry has 4 fields.

### 4c. A bottom input rises with the keyboard when an upper input takes focus

| Field | |
|---|---|
| Expected and actual | Expected (#133): tapping an input at the top leaves a bottom-pinned input where it is. Actual: the bottom input rises above the keyboard; the tapped input stays put and visible. Upstream's safe area includes the keyboard, and the root lays content out inside the safe area (`ui/context.go`, `SafeArea`), so this is upstream's design. The user decided not to change it (#230). |
| Where confirmed | MyGO `v0.10.0`, iPhone, iOS 27.0.1, 2026-11-20 (#230 build 3, again in builds 4 and 5). |
| Workaround | None. |
| How to recheck | In the 「測試」 app with a bottom-pinned input: keyboard down, tap the top input. Record whether the bottom input rises and whether the top one moves or is covered. |

## Local patch

`app/mygo-fixes.patch` fixes 4 upstream bugs of `v0.10.0`: 2 from build 5 of #230, 2 from #320. Only the iOS build applies it (`.github/workflows/ios.yml`, step 「套用本機 patch」): copy the pinned module to `$RUNNER_TEMP`, `patch -p1`, `go mod edit -replace` on the runner, then `go test ./ui -run 'Touch|Fling|Pan'` and `go test ./internal/mobile` in the patched copy. `go.mod` never commits the `replace`, and `pnpm check` runs on unpatched MyGO. Applying it to the Windows build is out of scope until the Windows spec.

To change the patch: copy the pinned module to the scratchpad (run `go list -m -f '{{.Dir}}' github.com/egoist/mygo` in the repo; inside the copy it returns the copy), `chmod -R u+w`, apply the patch, `git init` and commit it there, edit, then append `git diff --cached` (after `git add -A`) to `app/mygo-fixes.patch`. Check it applies to a fresh copy and the tests above pass.

| Fix | Symptom | Cause | Files | On upgrade |
|---|---|---|---|---|
| Keyboard type | Tapping straight from one input to another keeps the old keyboard (text keyboard on a decimal input). | Go moves the focus and raises `show` in one `setTextInput`. Swift takes the `becomeFirstResponder()` branch, a no-op for the current first responder, and never reaches `reloadInputViews()`. | `internal/mobile/ios/Sources/MyGoHost/SurfaceWindow.swift`: when already first responder and the traits or the input changed, call `reloadInputViews()` after `becomeFirstResponder()`. | No upstream issue or fix as of 2026-11-20. Keep it until upstream fixes it; check it still applies. |
| Catching a fling | A second flick during a fling stops the scroll instead of continuing it. | `ui/touch.go` `PointerDown` stops the fling and sets `swallow`, which drops every later move of that finger. | `ui/touch.go`, `ui/touch_test.go`: upstream commit `76516b5` (issue #2003, PR #2005) verbatim. No acceleration on repeated flicks. | Delete this part when the new release contains `76516b5`. |
| Overlapping taps | Two or three calculator keys pressed at once, or typed quickly so the fingers overlap, type no digit at all (#320). | `internal/mobile/surface.go` `touch` takes a second finger for a pinch: it cancels the first finger's press, and the second never presses. | `internal/mobile/surface.go`, `internal/mobile/taps_test.go`: a finger that lands while the first is still a tap (moved less than `platform.TouchSlop`) waits. If either lifts first, each taps, in the order they landed. When a third finger lands, the first taps and the second presses. A finger that tapped and stays down is kept in `tapped`: it no longer pinches or taps. If either slides `TouchSlop` or further first, they pinch as before. | No upstream issue or fix as of 2026-11-25 (upstream `main` still cancels). Keep it until upstream fixes it; check it still applies. |
| Touch hover | One finger holds a key and another drags on the screen: the key highlight follows the drag (#320). | During a pinch `internal/mobile/surface.go` sends the middle of the two fingers as `PointerMove`. `ui/input.go` `Hovered()` does not tell a finger from a mouse. | `ui/input.go`, `ui/touch_hover_test.go`: `Hovered()` returns false while `rt.lastPointerTouch` is true, as the scrollbars in `ui/paint.go` already do. The pressed look comes from `Pressed()` and does not change. | No upstream issue or fix as of 2026-11-25. Keep it until upstream fixes it; check it still applies. |

On every MyGO upgrade (#228 rule 7):

1. Read the release notes for breaking changes.
2. Recheck each Known deviation; delete fixed ones with their workaround code.
3. Check the patch still applies, and delete parts upstream fixed.
4. Run the iOS build: the fake-signing build must still pass (#229).
5. Ask the user to recheck on the 「測試」 app what only an iPhone shows.

## Keeping this doc current

A PR that changes a pattern, a workaround or the patch updates this doc in the same PR (#228 rule 8).
