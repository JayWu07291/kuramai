# MyGO local patch and upgrades

Read this doc before upgrading MyGO or changing the local patch. Everything else about MyGO is in `docs/agents/mygo.md`.

## Local patch

`app/mygo-fixes.patch` fixes 4 upstream bugs of `v0.10.0`. Only the iOS build applies it (`.github/workflows/ios.yml`, step 「套用本機 patch」): copy the pinned module to `$RUNNER_TEMP`, `patch -p1`, `go mod edit -replace` on the runner, then `go test ./ui -run 'Touch|Fling|Pan'` and `go test ./internal/mobile` in the patched copy. `go.mod` never commits the `replace`, and `pnpm check` runs on unpatched MyGO. Applying it to the Windows build is out of scope until the Windows spec.

To change the patch: copy the pinned module to the scratchpad (run `go list -m -f '{{.Dir}}' github.com/egoist/mygo` in the repo; inside the copy it returns the copy), `chmod -R u+w`, apply the patch, `git init` and commit it there, edit, then append `git diff --cached` (after `git add -A`) to `app/mygo-fixes.patch`. Check it applies to a fresh copy and the tests above pass.

| Fix | Symptom | Cause | Files | On upgrade |
|---|---|---|---|---|
| Keyboard type | Tapping straight from one input to another keeps the old keyboard (text keyboard on a decimal input). | Go moves the focus and raises `show` in one `setTextInput`. Swift takes the `becomeFirstResponder()` branch, a no-op for the current first responder, and never reaches `reloadInputViews()`. | `internal/mobile/ios/Sources/MyGoHost/SurfaceWindow.swift`: when already first responder and the traits or the input changed, call `reloadInputViews()` after `becomeFirstResponder()`. | No upstream issue or fix as of 2026-11-20. Keep it until upstream fixes it; check it still applies. |
| Catching a fling | A second flick during a fling stops the scroll instead of continuing it. | `ui/touch.go` `PointerDown` stops the fling and sets `swallow`, which drops every later move of that finger. | `ui/touch.go`, `ui/touch_test.go`: upstream commit `76516b5` (issue #2003, PR #2005) verbatim. No acceleration on repeated flicks. | Delete this part when the new release contains `76516b5`. |
| Overlapping taps | Two or three calculator keys pressed at once, or typed quickly so the fingers overlap, type no digit at all (#320). | `internal/mobile/surface.go` `touch` takes a second finger for a pinch: it cancels the first finger's press, and the second never presses. | `internal/mobile/surface.go`, `internal/mobile/taps_test.go`: a finger that lands while the first is still a tap (moved less than `platform.TouchSlop`) waits. If either lifts first, each taps, in the order they landed. When a third finger lands, the first taps and the second presses. A finger that tapped and stays down is kept in `tapped`: it no longer pinches or taps. If either slides `TouchSlop` or further first, they pinch as before. | No upstream issue or fix as of 2026-11-25 (upstream `main` still cancels). Keep it until upstream fixes it; check it still applies. |
| Touch hover | One finger holds a key and another drags on the screen: the key highlight follows the drag (#320). | During a pinch `internal/mobile/surface.go` sends the middle of the two fingers as `PointerMove`. `ui/input.go` `Hovered()` does not tell a finger from a mouse. | `ui/input.go`, `ui/touch_hover_test.go`: `Hovered()` returns false while `rt.lastPointerTouch` is true, as the scrollbars in `ui/paint.go` already do. The pressed look comes from `Pressed()` and does not change. | No upstream issue or fix as of 2026-11-25. Keep it until upstream fixes it; check it still applies. |

On every MyGO upgrade:

1. Read the release notes for breaking changes.
2. Recheck each Known deviation in `docs/agents/mygo.md`; delete fixed ones with their workaround code.
3. Check the patch still applies, and delete parts upstream fixed.
4. Run the iOS build: the fake-signing build must still pass.
5. Ask the user to recheck on the 「測試」 app what only an iPhone shows.

## Keeping this doc current

A PR that changes the patch or the upgrade steps updates this doc in the same PR.
