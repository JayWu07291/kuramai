---
version: alpha
name: Kuramai iPhone
description: How the Kuramai iPhone app looks. Spare and quiet, dark-first, one accent.
colors:
  light:
    background: "#ffffff"
    surface: "#f5f5f7"
    raised: "#ffffff"
    border: "#e3e3e6"
    text: "#181818"
    text-muted: "#6a6a6a"
    accent: "#0178a9"
    accent-text: "#ffffff"
    expense: "#b94642"
    income: "#267543"
    danger: "#d70015"
    quiet: "#7a869d"
    swatch-1: "#976a4e"
    swatch-2: "#ab5b79"
    swatch-3: "#8267ad"
    swatch-4: "#52779f"
    swatch-5: "#477c8a"
    swatch-6: "#417e78"
    swatch-7: "#428060"
    swatch-8: "#5d7d41"
    swatch-9: "#a76256"
    swatch-10: "#7b7367"
  dark:
    background: "#0b161a"
    surface: "#19272c"
    raised: "#324045"
    border: "#39464b"
    text: "#cad9de"
    text-muted: "#82959b"
    accent: "#47bbdf"
    accent-text: "#070e11"
    expense: "#e88081"
    income: "#76c598"
    danger: "#fd9b9b"
    quiet: "#9aa4b8"
    swatch-1: "#e6a078"
    swatch-2: "#d99cc8"
    swatch-3: "#af98e1"
    swatch-4: "#62abe7"
    swatch-5: "#5ac7c8"
    swatch-6: "#68c7b0"
    swatch-7: "#76c598"
    swatch-8: "#dfb76f"
    swatch-9: "#e88081"
    swatch-10: "#98acb3"
typography:
  title: { fontFamily: "-apple-system, PingFang TC", fontSize: 28px, fontWeight: 700, lineHeight: 34px }
  headline: { fontFamily: "-apple-system, PingFang TC", fontSize: 17px, fontWeight: 600, lineHeight: 22px }
  body: { fontFamily: "-apple-system, PingFang TC", fontSize: 17px, fontWeight: 400, lineHeight: 22px }
  body-strong: { fontFamily: "-apple-system, PingFang TC", fontSize: 17px, fontWeight: 500, lineHeight: 22px }
  subheadline: { fontFamily: "-apple-system, PingFang TC", fontSize: 15px, fontWeight: 400, lineHeight: 20px }
  subheadline-strong: { fontFamily: "-apple-system, PingFang TC", fontSize: 15px, fontWeight: 600, lineHeight: 20px }
  secondary: { fontFamily: "-apple-system, PingFang TC", fontSize: 13px, fontWeight: 400, lineHeight: 18px }
  calculator-key: { fontFamily: "-apple-system, PingFang TC", fontSize: 22px, fontWeight: 400, lineHeight: 28px }
  tab-label: { fontFamily: "-apple-system, PingFang TC", fontSize: 10px, fontWeight: 500, lineHeight: 12px }
rounded:
  tag: 8px
  input: 12px
  card: 20px
  menu: 20px
  dialog: 28px
  sheet: 36px
  full: 999px
spacing:
  unit: 4px
  space-2: 8px
  space-3: 12px
  page-x: 16px
  space-6: 24px
  space-8: 32px
  tap-target: 44px
  top-bar: 52px
  safe-top: 62px
  safe-bottom: 34px
  float-offset: 24px
  float-clearance: 102px
motion:
  press: { duration: 150ms, timingFunction: "cubic-bezier(0, 0, .58, 1)" }
  selection: { duration: 150ms, timingFunction: "cubic-bezier(.22, 1, .36, 1)" }
  toast-enter: { duration: 200ms, timingFunction: "cubic-bezier(0, 0, .58, 1)" }
  toast-exit: { duration: 150ms, delay: 1400ms, timingFunction: "cubic-bezier(.42, 0, 1, 1)" }
  empty-enter: { duration: 300ms, timingFunction: "cubic-bezier(0, 0, .58, 1)" }
  empty-exit: { duration: 180ms, timingFunction: "cubic-bezier(.42, 0, 1, 1)" }
  slide-in: { duration: 400ms, timingFunction: "cubic-bezier(0, 0, .58, 1)" }
  slide-out: { duration: 300ms, timingFunction: "cubic-bezier(.42, 0, 1, 1)" }
  grow-from-control: { duration: 400ms, timingFunction: "cubic-bezier(.32, .72, 0, 1)" }
  dialog-into-control: { duration: 300ms, timingFunction: "cubic-bezier(.32, .72, 0, 1)" }
  menu-into-control: { duration: 250ms, timingFunction: "cubic-bezier(.32, .72, 0, 1)" }
  row-into-page: { duration: 550ms, timingFunction: "cubic-bezier(.32, .72, 0, 1)" }
  page-into-row: { duration: 450ms, timingFunction: "cubic-bezier(.32, .72, 0, 1)" }
  indicator: { duration: 420ms, timingFunction: "cubic-bezier(.42, 0, .58, 1)" }
  capsule-shrink: { duration: 350ms, timingFunction: "cubic-bezier(.42, 0, .58, 1)" }
  confirm: { duration: 300ms, timingFunction: "cubic-bezier(.34, 1.56, .64, 1)" }
  loading: { duration: 1200ms, timingFunction: "cubic-bezier(.42, 0, .58, 1)" }
  page-content-in: { duration: 250ms, delay: 275ms, timingFunction: "cubic-bezier(0, 0, .58, 1)" }
  page-content-out: { duration: 150ms, timingFunction: "cubic-bezier(.42, 0, 1, 1)" }
  row-fade-out: { duration: 150ms, timingFunction: "cubic-bezier(.42, 0, 1, 1)" }
  card-in: { duration: 400ms, timingFunction: "cubic-bezier(0, 0, .58, 1)" }
  card-out: { duration: 150ms, timingFunction: "cubic-bezier(.42, 0, 1, 1)" }
  row-collapse: { duration: 250ms, delay: 100ms, timingFunction: "cubic-bezier(.42, 0, .58, 1)" }
  view-unroll: { duration: 450ms, timingFunction: "cubic-bezier(.42, 0, .58, 1)" }
  view-fade: { duration: 200ms, timingFunction: "cubic-bezier(0, 0, .58, 1)" }
  view-rest-in: { duration: 250ms, delay: 225ms, timingFunction: "cubic-bezier(0, 0, .58, 1)" }
  day-slide: { duration: 400ms, timingFunction: "cubic-bezier(.32, .72, 0, 1)" }
  compact-summary: { duration: 200ms, timingFunction: "cubic-bezier(0, 0, .58, 1)" }
  pad-out: { duration: 250ms, timingFunction: "cubic-bezier(.42, 0, 1, 1)" }
  refuse: { duration: 300ms, timingFunction: "cubic-bezier(0, 0, .58, 1)" }
components:
  window: { backgroundColor: "{colors.dark.background}", textColor: "{colors.dark.text}", typography: "{typography.body}" }
  button-primary: { backgroundColor: "{colors.dark.accent}", textColor: "{colors.dark.accent-text}", typography: "{typography.headline}", rounded: "{rounded.full}", height: 50px }
  button-primary-disabled: { backgroundColor: "color-mix(in srgb, #47bbdf 30%, #19272c)" }
  button-secondary: { backgroundColor: "{colors.dark.surface}", textColor: "{colors.dark.text}", typography: "{typography.headline}", rounded: "{rounded.full}", height: 50px }
  button-destructive: { backgroundColor: "{colors.dark.surface}", textColor: "{colors.dark.danger}", typography: "{typography.headline}", rounded: "{rounded.full}", height: 50px }
  button-icon: { textColor: "{colors.dark.text}", size: "{spacing.tap-target}" }
  chip: { backgroundColor: "{colors.dark.surface}", textColor: "{colors.dark.text}", typography: "{typography.subheadline}", rounded: "{rounded.full}", height: 32px, padding: "0 12px" }
  chip-selected: { backgroundColor: "{colors.dark.accent}", textColor: "{colors.dark.accent-text}" }
  tag: { backgroundColor: "{colors.dark.surface}", textColor: "{colors.dark.text}", typography: "{typography.subheadline-strong}", rounded: "{rounded.tag}", height: 28px }
  input: { backgroundColor: "{colors.dark.surface}", textColor: "{colors.dark.text}", typography: "{typography.body}", rounded: "{rounded.input}", height: 48px, padding: "0 12px" }
  input-label: { textColor: "{colors.dark.text-muted}", typography: "{typography.secondary}" }
  input-error: { textColor: "{colors.dark.danger}", typography: "{typography.secondary}" }
  calculator-key: { backgroundColor: "{colors.dark.raised}", textColor: "{colors.dark.text}", typography: "{typography.calculator-key}", rounded: "{rounded.full}", size: 56px }
  calculator-ok: { backgroundColor: "{colors.dark.accent}", textColor: "{colors.dark.accent-text}", typography: "{typography.headline}", rounded: "{rounded.full}", width: 56px, height: 120px }
  segmented-control: { backgroundColor: "{colors.dark.surface}", rounded: "{rounded.input}", padding: "{spacing.unit}" }
  segment-selected: { backgroundColor: "{colors.dark.raised}", textColor: "{colors.dark.text}", rounded: "{rounded.tag}" }
  card: { backgroundColor: "{colors.dark.surface}", textColor: "{colors.dark.text}", rounded: "{rounded.card}" }
  section-title: { textColor: "{colors.dark.text-muted}", typography: "{typography.secondary}" }
  row: { textColor: "{colors.dark.text}", typography: "{typography.body-strong}", height: 52px, padding: "0 16px" }
  row-detail: { textColor: "{colors.dark.text-muted}", typography: "{typography.secondary}" }
  row-divider: { backgroundColor: "{colors.dark.border}", height: 1px }
  total-expense-label: { textColor: "{colors.dark.expense}", typography: "{typography.body}" }
  total-income-label: { textColor: "{colors.dark.income}", typography: "{typography.body}" }
  subcategory-icon: { textColor: "{colors.dark.swatch-1}", size: 24px }
  dialog: { backgroundColor: "{colors.dark.surface}", textColor: "{colors.dark.text}", typography: "{typography.headline}", rounded: "{rounded.dialog}", padding: "{spacing.page-x}", width: 300px }
  bottom-sheet: { backgroundColor: "{colors.dark.surface}", textColor: "{colors.dark.text}", rounded: "{rounded.sheet}", padding: "{spacing.space-6}" }
  menu: { backgroundColor: "{colors.dark.surface}", textColor: "{colors.dark.text}", rounded: "{rounded.menu}" }
  toast: { backgroundColor: "{colors.dark.surface}", textColor: "{colors.dark.text}", typography: "{typography.subheadline-strong}", rounded: "{rounded.full}", height: 44px }
  top-bar: { textColor: "{colors.dark.text}", typography: "{typography.headline}", height: "{spacing.top-bar}" }
  tab-capsule: { backgroundColor: "{colors.dark.surface}", rounded: "{rounded.full}", width: 370px, height: 62px, padding: "{spacing.unit}" }
  tab: { textColor: "{colors.dark.text-muted}", typography: "{typography.tab-label}" }
  tab-selected: { backgroundColor: "{colors.dark.raised}", textColor: "{colors.dark.accent}", rounded: "{rounded.full}" }
  tab-add: { backgroundColor: "{colors.dark.accent}", textColor: "{colors.dark.accent-text}", rounded: "{rounded.full}", width: 56px, height: 44px }
  floating-action: { backgroundColor: "{colors.dark.surface}", textColor: "{colors.dark.text}", typography: "{typography.headline}", rounded: "{rounded.full}", height: 50px, padding: "0 20px" }
  month-day: { rounded: "{rounded.full}", size: 40px }
  month-day-picked: { backgroundColor: "{colors.dark.accent}", textColor: "{colors.dark.accent-text}" }
  chart-ring: { backgroundColor: "{colors.dark.surface}", size: 208px }
  empty-picture: { textColor: "{colors.dark.quiet}", size: 48px }
  empty-title: { textColor: "{colors.dark.text}", typography: "{typography.headline}" }
  empty-description: { textColor: "{colors.dark.text-muted}", typography: "{typography.subheadline}" }
---

# Kuramai iPhone

How the Kuramai iPhone app looks: tokens, rules and the reasons behind them. Behaviour lives in `GLOSSARY.md` and the specs; an ADR or `GLOSSARY.md` wins over this file.

The prototype from #363 (one runnable `index.html`) shows every component and screen: open it in a browser and use the phone. All five areas read and write one ledger, so a change in one area shows in the others. For sync & backup, pairing, version divergence, snapshot history and the offline banner, #409 (`prototype/409-screen-updates`) overrides #363. A rule here wins over the prototypes where they differ. Each component below names its `<template id>` in the prototype.

## Overview

Spare and quiet, after the white space, font weights and colors of Apple's website. About 90% of a screen is neutral (background, surface, text); the accent marks the one main action or key datum. Hierarchy comes from alignment, spacing, weight and lightness.

The tokens are the default themes: 藍調 for 淺色 (`colors.light`), 蔚藍漂流 for 深色 (`colors.dark`). In 設定 → 主題 the user picks a theme for each mode or makes their own, so a screen reads every color through its role and the theme decides the value. The appearance mode is 跟隨系統 (default), 淺色 or 深色. Component tokens name the dark role; in light mode each reads the same role from `colors.light`.

## Colors

- A theme sets 10 named colors (`background` 背景, `surface` 表面, `border` 分隔線, `text` 文字, `text-muted` 次要文字, `accent` 主色, `accent-text` 主色上的文字, `expense` 支出, `income` 收入, `danger` 錯誤) and the 10 subcategory swatches. The app derives the rest: `raised` (`surface` mixed 14% toward `text`), pressed and focus colors, and `quiet` for empty-state pictures.
- `accent` is the only emphasis color. `expense` and `income` are data colors: they mark a total's label (月支出, 月收入) and a net in a list row (a day, a calendar day, a month). A transaction's amount and a period's big total stay `text`; the sign says the way.
- A change against an earlier period (↑ $320, 比 10 月少 $2,991) is `text-muted`, its arrow or words carrying the direction.
- `text-muted` sits on `background` and `surface`, where it reaches 4.5:1; on `raised` it drops to about 3.4:1.
- Every text pair reaches 4.5:1 in both default palettes; every swatch reaches 3:1 on `background` and `surface`.
- A subcategory stores a swatch number and takes that swatch in the theme in use: in lists, on the categories page and in charts. In a grid to pick from, its icon takes `text`.
- A main category has no color of its own. In a chart it takes the swatch of its place in the user's order of main categories (expense and income counted apart): `swatch-1`, `4`, `2`, `6`, `3`, `10`, `7`, `9`, `5`, `8` in turn, so neighbours differ and a category keeps its color in every period.

### Built-in Themes & Derived Colors

Besides the two default themes above (`default-dark` 蔚藍漂流, `default-light` 藍調), the app ships 11 built-in themes (7 dark, 4 light; 13 total, defined in `screen/themes.go`). All text pairs reach 4.5:1 and all swatches reach 3:1 on `background` and `surface`.

| ID | Name | Mode | `background` | `surface` | `border` | `text` | `text-muted` | `accent` | `accent-text` | `expense` | `income` | `danger` |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| `lantiao-dark` | 藍調 | dark | `#0d1a22` | `#213039` | `#32424c` | `#d3e2eb` | `#8e9fab` | `#4cd2e2` | `#040c12` | `#cd8e93` | `#8dd09f` | `#ed838f` |
| `juniper` | 墨竹 | dark | `#0c1612` | `#1a2620` | `#2c3933` | `#d5e2db` | `#93a39b` | `#7ad4a5` | `#0e1914` | `#dc999e` | `#8ec899` | `#eb817f` |
| `amber` | 琥珀夜 | dark | `#19120c` | `#29211a` | `#3c342c` | `#e5dcd4` | `#a79c92` | `#f5b75b` | `#1b150e` | `#dc999e` | `#8ec899` | `#eb817f` |
| `wisteria` | 紫藤 | dark | `#15121b` | `#24212b` | `#37333e` | `#dfdce7` | `#a09caa` | `#dda7ea` | `#17141d` | `#dc999e` | `#8ec899` | `#eb817f` |
| `graphite` | 石墨 | dark | `#121416` | `#202326` | `#333639` | `#dbdee1` | `#9b9fa3` | `#66d5ba` | `#141619` | `#dc999e` | `#8ec899` | `#eb817f` |
| `midnight` | 午夜藍 | dark | `#0d1321` | `#1b2333` | `#2d3547` | `#d5def1` | `#949fb6` | `#91c1ff` | `#0f1624` | `#dc999e` | `#8ec899` | `#eb817f` |
| `terracotta` | 赤陶夜 | dark | `#1a110e` | `#2b201c` | `#3e332f` | `#e7dbd7` | `#aa9b96` | `#f1a366` | `#1d1411` | `#dc999e` | `#8ec899` | `#eb817f` |
| `paper` | 宣紙 | light | `#fdfaf3` | `#f3eee3` | `#e1dacd` | `#241f13` | `#706858` | `#4b6ab3` | `#fefbf7` | `#a74541` | `#317a45` | `#c52c2a` |
| `sky` | 晴空 | light | `#f6fbfe` | `#e7f0f5` | `#d2dce3` | `#182126` | `#5f6b73` | `#0071b3` | `#f9fcff` | `#a74541` | `#317a45` | `#c52c2a` |
| `tundra` | 苔原 | light | `#f7fbf7` | `#eaf1ea` | `#d5ddd5` | `#1a211a` | `#626c62` | `#267b4c` | `#fafdfa` | `#a74541` | `#317a45` | `#c52c2a` |
| `lilac` | 薄霧紫 | light | `#faf9ff` | `#efedf6` | `#dbd9e4` | `#201e27` | `#696773` | `#775cb8` | `#fcfbff` | `#a74541` | `#317a45` | `#c52c2a` |

- **Built-in swatch sets (`swatch-1`..`swatch-10`)**:
  - 7 dark built-ins (including `lantiao-dark`, contrast ≥ 4.53:1): `#bd8c6b`, `#bf8596`, `#9f8ec0`, `#799bc6`, `#60a3b8`, `#5da7a2`, `#72a684`, `#8ea16d`, `#c2877d`, `#a29784`.
  - 4 light built-ins (contrast ≥ 3.26:1): `#a67351`, `#a86c7e`, `#8775a9`, `#5f82b0`, `#428ba1`, `#3d908b`, `#578f6b`, `#758953`, `#ab6e64`, `#887f70`.
- **Derived colors** (sRGB linear interpolation `mix(base, target, p) = (1 - p) * base + p * target`):
  - `raised`: `mix(surface, text, 14%)` (`default-light` exception: `#ffffff`).
  - `button-primary-disabled`: background `mix(surface, accent, 30%)`; text `mix(surface, text, 45%)`.
  - `quiet`: `#9aa4b8` (dark) / `#7a869d` (light).
  - `pressed`: `mix(element-bg, text, 14%)` (`surface` for rows, `raised` for calculator keys).
  - `focus`: 2px `accent` ring drawn by the input/control.

## Typography

- The system font, which draws Chinese in PingFang TC. The user cannot change the font or its size.
- The scale is iOS's 28, 17 and 13 (`title`, `headline` and `body`, `secondary`), with 15 (`subheadline`) for chips, tags, toasts and empty-state descriptions. Exceptions: `calculator-key` 22 and `tab-label` 10.
- Digits that line up (amounts, totals, columns) use tabular figures.
- In an input an amount is `body` and starts at the left, like the text beside it.

## Layout

- Every space is a multiple of 4. Page content sits `page-x` from the sides.
- Tap targets are at least 44×44; a 32-high chip keeps a 44-high tap area.
- Edges line up: the rows of one column share the same left and right lines.
- An action keeps the layout still. A value that can appear, a longer code or a word like 今日 has its room reserved: fixed heights, fixed widths, centered text in a fixed box.
- What a row lacks takes no room: a row with one line is 52 high with its amount centred on the title.
- The main action of a screen sits in the easy one-hand zone (524–874).
- Tab content scrolls to the bottom edge under the tab capsule and ends with `float-clearance`; so does a page under its floating actions.
- Typing: the keyboard takes the bottom and the content above it shrinks. A panel pinned to the bottom collapses to the row being typed into, with 完成 at its right; the rest dims. A dialog with an input centres in the space above the keyboard.
- A row that scrolls sideways scrolls alone.
- A form page puts each label above its field, pins the primary button 34 above the bottom edge, and slides the calculator up over the button while an amount is typed.
- Offline never disables any control. Only when paired with cloud sync and offline, one centred `secondary` `text-muted` line under the top bar, with a cloud icon, reads 沒有網路 (with the pending upload count when unsynced changes exist). Unpaired standalone shows no offline banner.

## Elevation & Depth

- Levels read by lightness, higher is lighter in both palettes: level 0 `background` (the window), level 1 `surface` (cards, panels, sheets, dialogs, controls on the window), level 2 `raised` (a control on a level-1 container, the selected segment and tab).
- Bar material is `surface` at 72% with a 20 blur and saturate 180%, so content shows through dimly. It covers the top bar, the tab capsule, floating actions and the calculator; where blur is unavailable they take solid `surface`.
- Under the tab capsule the tab pages fade into a light progressive blur down to the screen's edge: from none at the capsule's top (86 above the screen's bottom edge) to a 6 blur at the edge, with `background` at 40% fading in alongside, so a list shows it goes on below. It stays at the end of the list too.
- Scroll containers show no scroll bars or indicators.
- An overlay (sheet, dialog, month panel) dims what is under it with black at 40%.
- Depth stays within these three levels; the app draws no shadows.

## Shapes

- The radius and the box decide the shape: below half the short side, a rounded rectangle with plain circular corners, MyGO's own `s.Radius`; at or above it, a capsule or a circle whose ends are true half circles. The app draws no continuous (squircle) corners of its own, so fills, clips, borders and the bar material all follow the same native corner.
- A capsule's and a circle's radius is written `999`, so the shape never depends on a measured height.
- Radii come from one base and one rule. The base is 12 (an input, the amount box, a box inside a card). A container's radius is 12 plus its padding to the boxes inside it: card and menu 20, dialog 28, Bottom Sheet 36. A box `p` in from a container of radius `R` takes `R − p`; below 8 the padding shrinks instead.
- Every panel pinned to the bottom edge takes the sheet's 36 on its top corners only: the calculator, the entry page's form, the input row on the keyboard.
- The one smaller radius is a tag's 8, for a small label in the middle of a row.
- Buttons, chips, capsules and round keys are capsules or circles by the rule above. The prototype's `corner-shape`, `kp-pill` and `kl-pill` are browser approximations; follow this section instead.

## Motion & Micro-interaction

Motion makes a change easy to follow: something opens, moves or changes state. Each animation takes the curve of its role:

| Curve | Role |
|---|---|
| ease-out | anything that enters |
| ease-out-strong | a small part settling right after a tap |
| ease-in | anything that leaves |
| ease-in-out | something that stays and changes place or size |
| overshoot | a small confirmation under 64, rare in a day (the streak) |
| spring | a release after a drag, from the finger's velocity |
| linear | a spinner |
| continuity | one state opening out of another |

- Small things take 150–250 ms in and 120–200 ms out; dialogs and panels 250–350 ms; pages and sheets 350–500 ms. An exit is shorter than its entrance.
- An entrance comes from where the thing belongs (a menu from its trigger, a toast from the top) and leaves the same way, reversed.
- Continuity: the element touched carries into what comes next. A row grows into its page, a dialog or menu grows out of the control that asked and goes back into it, the month title grows into the month panel, one indicator travels between choices.
- A tab switch slides the new tab's content in from its side of the capsule (±402) while the old one slides out; the capsule stays and its selected background slides.
- While a finger moves something, it follows 1:1; on release it finishes on the spring. A new action interrupts an animation from where it is.
- Reduced motion keeps the opacity changes and drops movement and scale; loading placeholders keep fading.
- Haptics: selection for a pick in a grid, segment or wheel; light for a drag crossing its threshold; success for a save or the streak; warning for a confirmed delete; error for a refused action; none for calculator keys.

| Animation | Trigger | Property | From | To | Curve |
|---|---|---|---|---|---|
| New page opens | a row, +, the pencil, a setting, an account picker, 掃描 QR code | page x | 402 | 0 | ease-out 400 ms; it covers the tab capsule |
| New page returns | back, ✓, a save, an account picked | page x | 0 | 402 | ease-in 300 ms; dragged from the left edge: 1:1, then spring |
| Entry page opens / closes | 記一筆; 轉帳, 兌換, 加值, 買進; a transfer row | page y | 874 | 0 | ease-out 400 ms / ease-in 300 ms |
| Row grows into its page | a transaction row, an account row, a main category row | the row's box; icon, title and amount fly | the row | the page | continuity 550 ms, back 450 ms; the page's content fades in after 50% |
| Tab switch | a tab in the capsule | content x; the selected background | ±402 from the new tab's side | 0 | ease-in-out 420 ms; the capsule stays |
| Bottom Sheet opens / closes | tags, a count, a sale, an opening balance, a custom period | panel y; backdrop | panel height; 0 | 0; 0.4 | ease-out 400 ms / ease-in 300 ms; dragged down past 80 closes it |
| Calculator opens / closes | an amount / OK on the last amount | panel y; the box's ring | panel height | 0; 2-wide `accent` | ease-out 400 ms / ease-in 250 ms |
| Dialog appears / closes | delete, archive, stop, unpair, restore, a date, a currency | position and scale; backdrop | the control, 0.16; 0 | centre, 1; 0.4 | continuity 400 ms / 300 ms back into the control |
| Menu opens / closes | its row or button | position and scale; options | the trigger, 0.2 | its place | continuity 400 ms, options from 160 ms 25 ms apart / 250 ms |
| Indicator moves | a segment, a tab, a month, a day | the selected background or circle | old choice | new choice | ease-in-out 420 ms, stretching to 1.22 × 0.85 on the way |
| Selection | a chip, a weekday, a date, a grid icon; the sync page's main button swapping (立即同步, 同步中…, 重新配對, 處理版本分歧) | fill or colour; the old button fades out, then the new one fades in | `surface`; `text` | `accent` | ease-out-strong 150 ms |
| Row leaves | a delete, an archive | opacity; then height | 1; its height | 0; 0 | ease-in 150 ms; height ease-in-out 250 ms, 100 ms later |
| Toast | a save, a delete, a pair, a sync | y; opacity; blur | -12; 0; 8 | 0; 1; 0 | ease-out 200 ms; leaves after 1.4 s, ease-in 150 ms |
| Input refused | a taken name, an amount past its limit, a date past a rule | field x; ring; message | 0 | -8, 6, -3, 0; 2-wide `danger` | ease-out 300 ms; haptic error |
| Empty state appears / leaves | nothing to show / content arrives; 同步與備份 switching between unpaired and paired; the snapshot list replacing its placeholders | opacity; y | 0; 6 | 1; 0 | ease-out 300 ms / ease-in 180 ms |
| Loading | fetching remote R2 snapshot list | placeholder opacity | 0.45 | 1 and back | ease-in-out 1.2 s, repeating |
| Capsules shrink / restore | scroll down past 24 / up | width, height, fill | 370 × 62 | one 60 round + | ease-in-out 350 ms |
| Top bar material | scroll 0 → 24 | material opacity | 0 | 1 | follows the scroll, linear 120 ms |
| Top bar summary | scroll past 180 / back | the line's height; opacity | 0; 0 | 15; 1 | ease-out 200 ms |
| Theme card appears / leaves | a saved new theme / a deleted one, after its page returns | opacity; scale | 0; 0.96 | 1; 1 | ease-out 400 ms / ease-in 150 ms; cards shown when the picker opens stay still |
| Colours change | appearance or theme | every colour | old | new | at once, no transition: MyGO's `SetTheme` cannot animate |
| Streak +1 | the day's first entry, back on 首頁 | the count's scale and opacity | 0.6; 0.4 | 1; 1 | overshoot 300 ms |
| List ↔ calendar | the calendar or list button on 首頁 | the calendar's clip; the shared day card's y; the rest's opacity | clipped to its top; ∓ the calendar's height; 0 | whole; 0; 1 | ease-in-out 450 ms; with no shared card everything fades ease-out 200 ms; beside a shared card the rest fades in ease-out 250 ms after 225 ms; back to the list the calendar rolls up into its top the same way |
| Day card changes | a day picked in the calendar | the card's x; opacity | ±32 from the side of the new day; 0 | 0; 1 | continuity 400 ms |
| Ring switches | the ring on 首頁, new month totals | each segment's length; the balance and budget segments' opacity | old | new | ease-in-out 420 ms |

## Voice & Content Strategy

- Screen text is Traditional Chinese, in the fewest words: an icon where it is clear, 新增 rather than 新增子類別. Write 瀏覽器 for the browser.
- A number next to Chinese takes a space on each side: 比 10 月, 3 筆.
- Amounts are the currency symbol, then the signed number: `$-14,500`, `¥1,100`. TWD is `$`; a shared symbol takes a prefix: `US$`, `HK$`, `CN¥`. A converted amount is a `secondary` line under it: `≈ NT$1,450・估算`.
- Dates: `2026 年 11 月`; under a year-month header `11/27 星期五`; alone `2026/11/27 星期五`, today `今日 2026/11/29 星期日`; a range `2026/11/01 – 2026/11/27`.
- A button is a verb. A delete, archive, unpair or stop is a secondary button with `danger` text.
- A dialog asks one `headline` question with two buttons, the safe one first: 刪除這筆交易？ Unpairing asks 解除雲端同步配對？ and explains it clears only the credentials in Keychain while keeping the local ledger intact.
- An R2 `403` banner offers 重新配對; version divergence opens a two-choice decision page (改用雲端版本 or 以本機版本強制上傳).
- An empty state names the state in its title (這個月還沒有交易, 尚未配對雲端同步), then one sentence: what happened, a reassurance (本機帳本不受影響) or the direct fix. It speaks plainly about what failed, what is safe and what to do next.
- The only explanatory text is an empty state's sentence and one `secondary` `text-muted` line under a field that can't change later (建立後不能改).

## Components

The look of each component is in its template in the prototype; this list adds the rules the template cannot show.

- **Button**: one primary per screen at most. Words make a capsule; an icon alone makes a 44×44 target with an accessibility label. A pinned primary that cannot be pressed stays opaque.
- **Chip**: a value to pick, in a row that scrolls sideways with 更多 outside the scroll at its right end.
- **Tag**: a small label around a code such as a currency, centred in a fixed width; locked, it looks the same.
- **Input**: focus is a 2-wide `accent` ring; an error is a 2-wide `danger` ring with its message under it in reserved room.
- **Amount box**: an input that opens the calculator. A converted amount or a rate is its second line. When an e-payment pays in a foreign currency, a second box 實際扣款 NT$ follows, prefilled at the market rate, and OK moves to it.
- **Calculator** (`KKeypad`): 5 columns; operators in `accent`; the 2-row key reads OK, or = while the amount holds an operator. With several amounts, OK moves to the next and the last one closes it (or saves, in a sheet). A 36×5 grabber; drag down past 80 to close.
- **Row** (`KRows`, `KAcctRows`): leading icon, title over an optional `row-detail`, the trailing value, then › when it opens a page. A hairline starts after the icon and stops 16 before the right edge. A value that can't change is `text-muted` with no ›.
- **Grouped list**: rows in a card, cards 16 apart, the section title above the card. A card grouped by date carries the date and its total as its first row, 44 high.
- **Swipe actions**: swiping a row left uncovers up to 2 actions of 72 wide inside its card; delete asks first. Delete shows only the trash icon on `danger`, with no word under it.
- **Stepper**: a date is one capsule with ‹ › and 今日 before today; tapping the date opens the date picker. A number sits between − and + circles.
- **Month grid**: 7 columns from 日 to 六, 6 weeks in a fixed box. Picked is an `accent` circle; today is `accent` text; a range joins its ends with `accent` at 16%. Its uses: the date picker (a dialog), the range calendar (a sheet), the schedule of 定期交易 (shows only), and the home calendar, which shows only the weeks of its month so the day's card sits right under it.
- **Selection**, lightest first: a view (segment, tab) gets a `raised` background that slides; a value among values gets an `accent` fill; an icon in a grid turns `accent` and its label semibold (line icons keep their stroke weight); a thing drawn in its own colors (a theme card, `KThemeCard`) gets a 3-wide `accent` ring 3 out.
- **Wheel**: a dialog whose list snaps its middle row into a `raised` capsule; 確定 applies it.
- **Chart**: the ring has a 24 band with segments 3 apart, its centre holding the period's total and comparison. Switching ring and bars keeps the chart's height and the switch in place. Picking a segment dims the others to 0.35.
- **Dialog**, **Bottom Sheet**, **Menu**: a dialog for a question or one value; a sheet for a short list to pick several from, with a 36×5 grabber; a menu for a few options next to their trigger.
- **Empty state** (`KEmpty`): picture, title, description, button, leaving out what it does not need. Sizes: page, row, menu, picked by the space. The picture is a two-tone icon in `quiet` (the body at 38%) or a wireframe of the screen. 重試 carries a reload icon that turns while it retries, with the empty state staying.
- **Loading**: placeholders in the shape of the content when fetching the remote R2 snapshot list; a failed load puts its empty state in their place at the same size.
- **Toast**: a capsule near the top with an `accent` check and one short line.
- **Tab capsule**: floats `float-offset` above the bottom edge with 首頁, 統計, 記一筆, 帳戶, 設定. Scrolling down shrinks it to one 60 round `accent` +; scrolling up restores it. A new page covers it.
- **Floating actions**: a page's actions (at most 2), each its own capsule `float-offset` above the bottom edge, 12 apart; they shrink to icons on scroll.
- **Top bar**: transparent at the top; the bar material fades in over the first 24 of scroll. The back button is a 44 button with a 24 icon at the left; the title is `headline`, centred.
- **Icons**: Kubai Icons `line` SVGs (`github.com/kubai087/kubai-icons/packages/mygo/line`) on a 24 grid, stroke 2; drawn at 18 their stroke is 1.5.

Choosing a component:

- A long list or one to search, and every account picker (付款帳戶, 轉出, 轉入, 交割帳戶): a new page from the right listing only what the field allows.
- A short list to pick several from, with an add: a Bottom Sheet.
- A question or one value to type: a dialog. A date: the date picker, growing from the date it changes. A code from a long fixed list (a currency): a wheel.
- A few options next to their trigger: a menu. A row's actions: swipe left.

## Do's and Don'ts

- Do show secondary actions on intent: swipe a row for its actions, tap into an area for its buttons.
- Do pair every color meaning with a sign or a word.
- Do keep one box per level; dividers belong to grouped lists and form rows.
- Do keep colors calm: flat fills from the theme, low-saturation swatches.
- Do keep frosted glass to the bar material, and pictures to empty states. The app uses no liquid glass, emoji or decorative animation.

## iPhone

- Screen 402×874 points (3×), top safe area 62, bottom 34. Dynamic Island 126×37, 11 from the top; home indicator 134×5, 8 from the bottom. The device frame is `DeviceFrame`.
- One-hand zones from the top: hard 0–218, reach 218–524, easy 524–874.
- The keyboard is about 336 high with the Chinese candidate bar.
- The app draws its own tab capsule, top bar and Bottom Sheet: UIKit would draw them in liquid glass.
