# DESIGN.md

How the native apps (iPhone, Windows) look. Appearance only: behaviour lives in `GLOSSARY.md`, the issues and the tests. Format: the 8 sections of Google's DESIGN.md spec (#128 decision 4) plus 2 platform sections. This is the development-period look (#231 L); values and YAML tokens come in the polish period. The PWA keeps its own design system (`docs/agents/design-system.md`) until the switch.

Conflict rules (#128 decision 3): an ADR or `GLOSSARY.md` beats this doc. A rule MyGO cannot draw becomes the simplest thing MyGO can, recorded here as a deviation.

## Overview

Plain and clear: MyGO's built-in default theme, unchanged, light or dark following the system. Every screen reads its colors and sizes from `c.Theme()`, so a later theme change reaches every screen at once.

## Colors

- Only theme colors: `Text`, `TextMuted` (secondary text), `Accent` (primary buttons, the selected tab), `Danger`, `Success`, `Border`, `Background`, `Surface`.
- Expense is `Danger`, income is `Success`. A sign or a word always goes with the color.
- Errors are `Danger` text.

## Typography

The theme's font. Sizes in use: 28 bold (page title, the month on the home screen, the amount box), 24 (tab icons), 20 bold (prompt heading, the entry page title), 17 (rows, totals, the second amount of an edited transaction and the version line), 13 (secondary lines: original-currency balance, section labels, day headers, why an entry was not saved, 估算, the Worker URL), 11 (tab labels).

Amounts read "currency code, space, signed number": `TWD -14,500`, `JPY 49,000`, `USD 10.50` (`screen.FormatAmount`). Income and expense on the home screen also carry `+`: `TWD +48,000` (`screen.FormatSigned`). Transfers have no sign and the plain `Text` color.

## Layout

Spacing comes from `t.Space(n)` (n × the theme's 4 DIP unit). Page padding is `Space(4)` sideways and `Space(3)` vertically; rows use the same. Tap targets are at least 44 high.

## Elevation & Depth

Flat: dividers (`ui.Divider`) separate rows and the tab bar. No shadows of our own.

## Shapes

The theme's `Radius`, unchanged.

## Components

Built-in MyGO widgets first. Each own component gets one line here (name: purpose).

- Tab bar (`app/ios/layout.go`, `tabBar`): bottom row of icon-over-label tabs; selected tab in `Accent`, the others `TextMuted`.
- Account row (`accountRows`): name on the left; balance on the right with the original-currency balance under it in `TextMuted`; `—` when the balance has not been read.
- Icon button (`iconButton`): a 44×44 `ui.Button` with only an icon and a `Label`.
- Totals (`app/ios/home.go`, `totals`): 月支出, 月收入, 結餘, one line each; a hidden 結餘 reads `••••`, an unread month `—`.
- Day header and transaction row (`homeDay`, `homeRow`): date and day total; title over a `TextMuted` detail on the left, amount over 估算 or the received amount on the right.
- Amount box and keypad (`app/ios/entry.go`, `amountBox`, `keypad`): the typed expression in 28 bold on `Surface`, its total and, when editing an exchange or an e-payment abroad, the second amount under it; a 4-column grid of `ui.Button` at the bottom, hidden while a text input has the focus.
- Entry bar (`entryBar`): 取消, the title and 儲存 on one line above the scrolling fields.
- Text field and date field (`input`, `dateField`): a 13 `TextMuted` label over a built-in `TextInput`, or over 前一天 / 後一天, the date and a `DateInput`.
- Delete button (`app/ios/entry.go`, `deleteField`): a full-width 44-high button in `Danger` text under the fields of an edited transaction.
- Delete question (`deleteDialog`): a `ui.Modal` with a 17 bold question, what it means in `TextMuted`, then 不刪除 and 刪除 (`Danger`).
- Failed entry (`app/ios/home.go`, `failedEntry`): at the top of the home list, what was not saved and why in `Danger`, with 再送 1 次, 修改 and 不存 (再送 1 次 and 不再送 when the result is unknown; no 修改 for a delete, whose last button is 不刪除; only the last button for a conflict). Every tab shows a 17 `Danger` line above the tab bar. Saving itself shows no progress.
- Chips (`chips`): a wrapping row of `ui.Toggle`, one or several chosen, under a 13 `TextMuted` label.

Icons: Remix Icon line SVGs (Apache-2.0, v4.6.0 from `unpkg.com/remixicon@4.6.0/icons/`), stored in `app/ios/icons/remix/` and drawn with `ui.Icon`, which takes the text color. Category icon codes stay as in `worker/src/category-style.ts`.

## Do's and Don'ts

- Do keep the screen spare: one title, the content, the next action.
- Do pair every color meaning with a sign or a word.
- Do write 瀏覽器 (the browser) in screen text, docs and issues, never a browser's name: the app opens the system's default browser, and the user's iPhone default is Edge, not Safari. A browser's name stays only where a fact holds for that browser alone (ADR-0005's WebKit support).
- Do use only MyGO's built-in animations, and only for transitions.
- Don't use frosted glass or liquid glass, emoji, decorative illustrations, or decorative animation.

## iPhone

- Content lays out inside the safe area (MyGO's root does this); a bottom input rises with the keyboard by upstream design (`docs/agents/mygo.md`, deviation 4c).
- Deviation: the tab bar is drawn by the app, not `mygo.NewTabs`. iOS draws UIKit's tab bar in liquid glass, which the Don'ts rule out.
- Check layouts at 402×874 in `ui.NewTester`; the look and feel only the user can check on the 「測試」 app.

## Windows

Empty until the Windows spec.
