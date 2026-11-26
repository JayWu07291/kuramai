# DESIGN.md

How the native apps (iPhone, Windows) look. Appearance only: behaviour lives in `GLOSSARY.md`, the issues and the tests. Format: the 8 sections of Google's DESIGN.md spec (#128 decision 4) plus 2 platform sections. This is the development-period look (#231 L); values and YAML tokens come in the polish period.

Conflict rules (#128 decision 3): an ADR or `GLOSSARY.md` beats this doc. A rule MyGO cannot draw becomes the simplest thing MyGO can, recorded here as a deviation.

## Overview

Plain and clear: MyGO's built-in default theme, unchanged, light or dark following the system. Every screen reads its colors and sizes from `c.Theme()`, so a later theme change reaches every screen at once.

**Reference screens**: before laying out an app screen, read its artboard in the design draft (https://claude.ai/artifact/9RL3a6sR39izF2jsoUjNSH, `project/Paper-*.dc.html`; read it with the Artifact tool) and, for a screen that exists, the current iPhone app's screen in `app/ios/`. Take their structure: what sits where, which parts scroll, which open a sheet. Colors, sizes and fonts stay this doc's (the user's rule after #292's device check, #231 comment of 2026-11-24). The polish period refines the rest.

## Colors

- Only theme colors: `Text`, `TextMuted` (secondary text), `Accent` (primary buttons, the selected tab, the waiting calculator operator, a set chip value), `Danger`, `Success`, `Border`, `Background`, `Surface`.
- Expense is `Danger`, income is `Success`. A sign or a word always goes with the color. On the home screen only the month totals and the day totals have these colors (a day total by its sign, 0 in `Text`); every row's amount is `Text`.
- Errors are `Danger` text.
- Exception: subcategory icons on the home screen and the categories page use the subcategory's own color (#286). Everywhere else, the entry page's subcategory grid included, icons take the text color.

## Typography

The theme's font. Sizes in use: 28 bold (page title, the month on the home screen, the amount box), 24 (tab icons, subcategory cell icons), 22 (calculator keys), 20 bold (prompt heading, two amount boxes), 17 (rows, totals, entry tabs, the second amount of an edited transaction and the version line), 13 (secondary lines: original-currency balance, section labels, day headers, why an entry was not saved, 估算, the Worker URL), 11 (tab labels).

Amounts read "currency code, space, signed number": `TWD -14,500`, `JPY 49,000`, `USD 10.50` (`screen.FormatAmount`). The home screen's month totals, day totals and rows read "symbol, number" with no `+` and no code: `$-14,500`, `$48,000`, `¥50,000` (ADR-0029, ADR-0030); the rows take the input amount times its kind's multiplier; a foreign row's TWD amount under it keeps the code (`TWD -10,000 估算`).

## Layout

Spacing comes from `t.Space(n)` (n × the theme's 4 DIP unit). Page padding is `Space(4)` sideways and `Space(3)` vertically; rows use the same. Tap targets are at least 44 high.

## Elevation & Depth

Flat: dividers (`ui.Divider`) separate rows and the tab bar. No shadows of our own.

## Shapes

The theme's `Radius`, unchanged.

## Components

Built-in MyGO widgets first. Each own component gets one line here (name: purpose).

- Tab bar (`app/ios/layout.go`, `tabBar`): bottom row of icon-over-label tabs; selected tab in `Accent`, the others `TextMuted`.
- Account row (`app/ios/accounts.go`, `accountRows`): a row that opens 帳戶設定: the account's icon (24, `TextMuted`; `wallet` or `landmark` when it has none), the name over a 13 `TextMuted` line (a TWD account's opening balance, or a foreign account's 換匯成本 note), then the balance with the original-currency balance under it in `TextMuted`, and a `TextMuted` arrow. `—` when the balance has not been read. A negative balance has only its sign, no color.
- Account sheets (`accountSheets`): Bottom Sheets drawn over every tab, one at a time: 新增付款帳戶 or 帳戶設定 (名稱; on a new account the 種類 and 幣別 chips; on an existing one the currency, the opening balance, 設定期初餘額, 盤點現金 for an active cash account, 儲存, and 封存這個帳戶 in `Danger` or 取消封存), 期初餘額 (the amount box, 2 boxes 期初 and 台幣成本 on a foreign account, 開帳日, the calculator) and 現金盤點 (實際金額, 盤點日, 帳上餘額, 差額, 差額的台幣 on a foreign account, the calculator, 刪除這次盤點 behind a delete question). While a change is sent the sheet stays open with a spinner and its buttons disabled; offline they are disabled with a 13 `TextMuted` note.
- Icon button (`iconButton`): a 44×44 `ui.Button` with only an icon and a `Label`.
- Totals (`app/ios/home.go`, `totals`): 月支出, 月收入, 結餘, one line each; a hidden 結餘 reads `••••`, an unread month `—`.
- Day header and transaction row (`homeDay`, `homeRow`): date and day total; the icon (24; the subcategory's in its own color, `Text` without one; the transfer icon in `Text` on a transfer), title over a `TextMuted` detail, then the amount over the TWD amount (or 上線後計算) and 排隊中 in 13 `TextMuted`. Under the totals, 另有 N 筆排隊中 in 13 `TextMuted`.
- Entry header (`app/ios/entry.go`, `entryHeader`, `kindTabs`): 返回 (an icon button), then the 支出, 收入 and 轉帳 tabs in the middle: 17, the chosen one `Accent` and bold over a 2-high `Accent` bar, the others `TextMuted`; a kind the transaction cannot change to is disabled. On the right: 刪除這筆交易 (an icon button) on an edited transaction, the spinner while the settings load, 管理 (opens the categories page), or nothing on a transfer.
- Subcategory grid (`subcategoryGrid`): the scrolling top of the entry page, 4 columns of `ui.Toggle` cells, each the subcategory's icon (24) over its name (13), every subcategory of the kind in the order the screen state gives, with no 主類別; the last cell is 新增子類別, disabled offline. A transfer shows the 轉出帳戶 and 轉入帳戶 chips there instead.
- Entry panel (`entryPanel`): fixed under the grid on `Surface`, top to bottom: the amount row, the item chip row, the detail chip row, the date row and the calculator. The calculator is hidden while a text input has the focus or a Bottom Sheet is open.
- Amount row (`app/ios/entry_amount.go`, `amountRow`, `amountBox`): the subcategory's icon (a transfer's icon on a transfer), the currency button (the code; disabled when the account fixes the currency; none on a transfer), the amount box and the 品項 input. The amount box is the number in 28 bold on `Background`, `TextMuted` while it is the last amount; for an exchange or an e-payment abroad from a TWD bank account, 2 boxes in 20 with their name and currency in 11, and the box the keypad types into has a 2-wide `Accent` border. Under the row, a problem in 13 `Danger`, and the conversion note, the exchange rate and an edited exchange's gain or loss in 13 `TextMuted`.
- Used chips (`app/ios/used_chips.go`, `usedChips`): one line that does not scroll: the used items, merchants or tags as `ui.Toggle`s in the order the screen state gives, as many as fit the window's width (measured with `MeasureText`), then 更多 at the right end, which opens the Bottom Sheet listing all. Tapping the chosen item or merchant clears it.
- Detail chips (`detailChips`, `chip`): one line that scrolls sideways. 付款 (account, and the method when the account allows more than one), 店家, 標籤 and 備註, each a button with a `TextMuted` icon (17) and the value, in `Accent` when set.
- Date row (`dateRow`): 前一天, the date in `TextMuted` and the `DateInput`, 後一天.
- Calculator (`app/ios/calculator.go`, `calculator`): 5 columns of 44-high `ui.Button`s in 22: `7 8 9 ÷ AC`, `4 5 6 × ⌫`, `1 2 3 +`, `00 0 . −`; OK spans rows 3 and 4 as a `PrimaryButton` and reads 「=」 while an operator waits. Operators, AC and ⌫ are `Accent`; the waiting operator is lit (`Accent` background, `AccentText`). One component for every amount typed on the calculator; the opening balance and the cash count use it too (#293).
- Bottom Sheet (`app/ios/sheet.go`, `bottomSheet`): our own, drawn in `ui.Overlay`, not the system sheet: a dimmed backdrop, then a panel on `Background` at the bottom with the title (17 bold) and 關閉, and its content scrolling under them. It keeps clear of the keyboard (`SafeArea`). A tap on the backdrop or Escape closes it.
- Entry sheets (`app/ios/entry_dialogs.go`, `entrySheets`): 付款帳戶和方式 (or 存入帳戶) with the account and method chips; 店家 and 標籤 with a 新的… input and 新增 on top, a row of the used ones under it, and 更多 opening 全部店家 or 全部標籤; 備註 with its input; 更多品項 with every used item as a full-width button. A merchant or an item chosen closes its sheet; tags stay open for several.
- Currency wheel (`currencyDialog`): a `ui.Modal` in the middle with 幣別, a 5-row wheel that snaps a row to the middle (`ScrollSnap`), each row 「代碼 名稱 符號」 (the middle one bold on `Surface`, the others `TextMuted`), then 取消 and 選這個幣別. Tapping a row scrolls it to the middle.
- Delete question (`deleteDialog`): a `ui.Modal` with a 17 bold question, what it means in `TextMuted`, then 不刪除 and 刪除 (`Danger`).
- Failed entry (`app/ios/home.go`, `failedEntry`): at the top of the home list, 送出失敗 (or 不知道有沒有存到, 沒有刪除) and why in `Danger`, with 重試, 修改 and 丟棄 (`Danger`); no 修改 when the result is unknown or for a delete. Every tab shows a 17 `Danger` line above the tab bar. Saving itself shows no progress.
- Conflict page (`app/ios/conflict.go`, `conflictView`): drawn in place of the tabs while a conflict waits. 衝突 (28 bold), the transaction, a 13 `TextMuted` line and 還有 N 筆要選; then a scrolling list with 這台 and 別台 side by side: each field's label in 13 (`Accent` and 「・不同」 when the 2 differ, the values bold), or the 刪除這筆交易 and 別台已刪除這筆交易 notes in `Danger`. Fixed under it: 保留這台的版本 (`PrimaryButton`, disabled when the other device deleted it) and 保留別台的版本.
- Logout question (`app/ios/layout.go`, `logoutDialog`): a `ui.Modal` with 還有 N 筆排隊中的交易沒送出 (17 bold), what logging out does in `TextMuted`, then 取消登出 and 丟棄這些交易並登出 (`Danger`), full width.
- Update notice (`view`): APP 版本太舊，請到 SideStore 更新。 in `Danger` above the tab bar.
- Chips (`chips`): a wrapping row of `ui.Toggle`, one or several chosen, under a 13 `TextMuted` label.
- Name dialog (`nameDialog`): a `ui.Modal` for 新增子類別, with a 17 bold title, a 名稱 input, the 主類別 chips, the error in `Danger`, then 不新增 and 新增.
- Categories page (`app/ios/categories.go`, `categoriesView`): opened by 管理 on the entry header (not on a transfer); 返回, the title and 重新讀取, then 4 tabs drawn like the entry tabs: 支出, 收入, 標籤, 店家. A kind tab lists each 主類別 as a 13 `TextMuted` header row, its subcategories as rows with the icon in the subcategory's own color and a system note in 13 `TextMuted`, and 新增子類別; then 新增主類別 and 已封存. 標籤 and 店家 list names in the screen state's order under 新增標籤 or 新增店家. Every row opens its Bottom Sheet: 名稱, for a subcategory also the 主類別 chips, a 6-column icon grid in the chosen color and the 10 color swatches; 儲存 or 新增, and 封存 or 取消封存 except on a system subcategory.

Icons: Remix Icon line SVGs (Apache-2.0), drawn with `ui.Icon`, which takes the text color. Tab and button icons are in `app/ios/icons/remix/`: v4.6.0, and v4.9.0 for those the entry page added in #321 (taken from `@remixicon/react`). Category icons are v4.9.0 in `app/ios/icons/category/`, one file per code of `rules.Icons` named by the code; a subcategory without an icon shows `ellipsis`. Each code is this Remix icon (`<name>-line.svg`): `app-window` window, `award` award, `beer` beer, `bike` bike, `book-open` book-open, `briefcase` briefcase, `building-2` building, `bus` bus, `cake` cake-3, `car` car, `car-taxi-front` taxi, `cloud` cloud, `coffee` cup, `cookie` cookie, `cup-soda` drinks-2, `disc-3` album, `egg-fried` bread, `ellipsis` more, `film` film, `flower` flower, `fuel` gas-station, `gamepad-2` gamepad, `gift` gift, `graduation-cap` graduation-cap, `hand-coins` hand-coin, `heart` heart, `heart-pulse` heart-pulse, `hotel` hotel, `house` home-4, `landmark` bank, `laptop` macbook, `moon` moon, `music` music-2, `phone` phone, `pill` capsule, `plane` plane, `repeat` repeat, `scissors` scissors, `shirt` shirt, `shopping-bag` shopping-bag, `shopping-basket` shopping-basket, `shopping-cart` shopping-cart, `smartphone` smartphone, `soup` bowl, `sparkles` sparkling, `sprout` plant, `square-parking` parking, `stethoscope` stethoscope, `sticker` emoji-sticker, `store` store-2, `ticket` ticket, `train-front` train, `trending-up` stock, `tv` tv-2, `users` group, `utensils` restaurant, `wallet` wallet-3, `zap` flashlight.

## Do's and Don'ts

- Do keep the screen spare: one title, the content, the next action.
- Do pair every color meaning with a sign or a word.
- Do write 瀏覽器 (the browser) in screen text, docs and issues, never a browser's name: the app opens the system's default browser, and the user's iPhone default is Edge, not Safari. A browser's name stays only where a fact holds for that browser alone.
- Do use only MyGO's built-in animations, and only for transitions.
- Don't use frosted glass or liquid glass, emoji, decorative illustrations, or decorative animation.

## iPhone

- Content lays out inside the safe area (MyGO's root does this); a bottom input rises with the keyboard by upstream design (`docs/agents/mygo.md`, deviation 4c).
- Deviation: the tab bar is drawn by the app, not `mygo.NewTabs`. iOS draws UIKit's tab bar in liquid glass, which the Don'ts rule out.
- Check layouts at 402×874 in `ui.NewTester`; the look and feel only the user can check on the 「測試」 app.

## Windows

Empty until the Windows spec.
