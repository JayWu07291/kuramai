---
version: alpha
name: Ledger · 帳本紙
description: |
  淺色優先、像一本紙本帳簿的記帳介面：米白紙底、細線分格、藍黑墨水當強調色，
  支出用帳簿傳統的朱紅，收入用松綠。深色模式是暖炭灰，不是冷黑。
colors:
  primary: "#1f3a5f"
  on-primary: "#fbf8f2"
  primary-pressed: "#16304f"
  background: "#f7f3ec"
  surface: "#fffdf9"
  surface-raised: "#fffdf9"
  surface-sunken: "#efe9df"
  ink: "#1f1c18"
  ink-muted: "#6b6358"
  ink-faint: "#a39a8c"
  hairline: "#e2d9cb"
  rule-strong: "#cbbfac"
  expense: "#b3412e"
  income: "#2f6f4e"
  destructive: "#b3412e"
  ring: "#1f3a5f"
  overlay: "rgba(31, 28, 24, 0.35)"
  background-dark: "#22201d"
  surface-dark: "#2b2825"
  surface-raised-dark: "#2b2825"
  surface-sunken-dark: "#1a1816"
  ink-dark: "#f2ece2"
  ink-muted-dark: "#b2a897"
  hairline-dark: "#3a3632"
  primary-dark: "#9fbfe6"
  on-primary-dark: "#16202c"
  expense-dark: "#e8806b"
  income-dark: "#7cc49c"
  cat-food: "#c2703d"
  cat-shopping: "#b5577a"
  cat-fun: "#7a5ea8"
  cat-transport: "#3f6fa3"
  cat-living: "#3e8c84"
  cat-learning: "#5f8a3a"
  cat-health: "#b3412e"
  cat-digital: "#2f8aa3"
  cat-other: "#8a8174"
typography:
  amount-display:
    fontFamily: system-ui
    fontSize: 28px
    fontWeight: 400
    lineHeight: 1.2
    fontFeature: '"tnum"'
  keypad-key:
    fontFamily: system-ui
    fontSize: 22px
    fontWeight: 400
    lineHeight: 1
    fontFeature: '"tnum"'
  page-title:
    fontFamily: system-ui
    fontSize: 20px
    fontWeight: 600
    lineHeight: 1.4
  day-heading:
    fontFamily: system-ui
    fontSize: 13px
    fontWeight: 600
    lineHeight: 1.4
    letterSpacing: 0.04em
  body:
    fontFamily: system-ui
    fontSize: 16px
    fontWeight: 400
    lineHeight: 1.55
  label:
    fontFamily: system-ui
    fontSize: 14px
    fontWeight: 500
    lineHeight: 1.4
  caption:
    fontFamily: system-ui
    fontSize: 13px
    fontWeight: 400
    lineHeight: 1.45
rounded:
  sm: 12px
  md: 14px
  lg: 18px
  xl: 24px
  full: 9999px
spacing:
  unit: 4px
  gutter: 20px
  gap-keypad: 6px
  gap-row: 12px
  key-height: 54px
  header-height: 56px
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.md}"
    height: 46px
  keypad-key:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    typography: "{typography.keypad-key}"
    rounded: "{rounded.md}"
    height: "{spacing.key-height}"
  keypad-ok:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.md}"
  entry-panel:
    backgroundColor: "{colors.surface-sunken}"
    rounded: "{rounded.xl}"
  category-cell-selected:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    rounded: "{rounded.lg}"
  transaction-row:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    padding: 12px
  day-group:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.lg}"
  fab:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.full}"
    size: 56px
  drawer:
    backgroundColor: "{colors.background}"
    rounded: "{rounded.xl}"
  badge-estimate:
    backgroundColor: "{colors.surface-sunken}"
    textColor: "{colors.ink-muted}"
    rounded: "{rounded.sm}"
---

# 帳本紙

> **已選定**：Ledger 採用這個方案的版面和設計語言，配色留給 #19 再微調。記帳頁原型定案後調整了圓角（改成 iOS 式平滑圓角並加大）、字級（12／14／16／22／28）和框線（拿掉，只靠底色區隔），以 `docs/design/entry-page.md` 和 ADR-0005 為準。

## Overview

把手機變成一本攤開的帳簿。米白色的紙、淡淡的格線、藍黑墨水寫下的數字；支出用帳簿上傳統的朱紅，收入用松綠。這是五個方案裡**最溫暖、最有個性**的一個，適合想讓記帳變成每天一個小儀式的人。

感覺是**安靜、手作、有質感**，像在咖啡店翻開自己的手帳。深色模式不是冷黑，而是暖炭灰，晚上看也不刺眼。

**參考**：Claude、Cursor、Intercom（暖米白底取代純白，用細線和墨色對比取代陰影）、Oura（紙張底色上的卡片才用白色、強調色一個畫面只出現一次、大地色系只當插圖和資料色）、Mastercard（溫暖的石灰米色、編輯感）、Warp（暖炭灰的深色模式）。

## Colors

- **藍黑墨水（primary `#1f3a5f`）**：唯一的動作色，像鋼筆墨水。用在 OK、＋記一筆、選中的分頁和焦點外框。在米白紙上對比約 11:1。
- **紙張層次**：`background`（米白紙）→ `surface`（更白的卡片紙，放交易分組和數字鍵）→ `surface-sunken`（略深的米色，記帳頁下方的輸入面板，像帳簿的書背）。
- **細線**：`hairline` 畫交易列之間的格線，`rule-strong` 只用在每天分組的上緣，像帳簿的日期線。
- **朱紅與松綠**：支出 `expense`、收入 `income`，都是帶灰的傳統色，不搶過墨水色。刪除和錯誤也用朱紅，但一定有文字說明。
- **小類色**（`cat-*`）：降低飽和度的大地色系，放在紙上不會像貼紙一樣跳出來。
- **深色模式**（`*-dark`）：暖炭灰底、米白字；墨水色換成淺藍 `#9fbfe6`、上面放深色字，朱紅和松綠也提亮。

## Typography

只用系統字型。字重只用 400 和 600：金額和數字鍵都是 400，像用筆寫上去而不是印上去。字級只用 12／14／16／22／28 五級，對照見 `docs/design/entry-page.md`。

- **day-heading**（13px／600／字距 0.04em）：每天分組的標題「10/21（三）」，略微拉開字距，像帳簿的日期欄。
- **amount-display**（28px／400）：輸入中的金額；有算式、估算或上次金額時縮成 22px。
- 所有數字用等寬數字（`tnum`）。

## Layout

- 左右留白 20px，比其他方案寬一點，留出紙張的呼吸感。
- 首頁的交易**依天分組放進一張張 `day-group` 卡片**，卡片上緣是 `rule-strong` 的日期線，裡面每筆用 `hairline` 分隔。
- 記帳頁：小類格在上，下方 `surface-sunken` 面板裝品項、金額和數字鍵；數字鍵是白色的紙片，間距 6px。

## Elevation & Depth

**不用陰影，用紙的厚薄。** 頁面是米白紙，卡片和數字鍵是更白的紙，輸入面板是更深一點的紙。記帳頁的數字鍵、標籤、輸入框不加框線，只靠紙的深淺區隔；`hairline` 細線只用在列表分隔。只有浮動的＋記一筆按鈕有一層很淡的暖色陰影。Drawer 的遮罩是帶暖色的半透明炭灰。

## Shapes

iOS 式的平滑圓角（squircle，平滑度 0.6，做法見 ADR-0005）：標籤和輸入框 12px、數字鍵和日期列 14px、小類格 18px、面板和 Drawer 頂角 24px。＋記一筆和小類圖示是正圓。選中框和聚焦框沿同一條平滑路徑畫。

## Components

- **按鈕**：主要按鈕藍黑墨水底、米白字、6px 圓角；次要按鈕是白紙底加 `hairline` 外框。
- **數字鍵**：白色紙片、墨色數字、沒有外框；運算符號和 AC 用墨水色字；OK 是藍黑墨水色長條。
- **小類格**：選中時白紙底，加 2px 墨水色內框。
- **快捷標籤**：白紙小卡、沒有外框；選中時淺藍底加 1.5px 墨水色內框，不用實心墨水色。
- **交易列**：放在當天的 `day-group` 卡片裡；金額用朱紅或松綠，支出前面加「−」。
- **Badge**：「估算」用 `surface-sunken` 底、`ink-muted` 字，像鉛筆寫的暫記。
- **Tabs**：底線式（line），選中的分頁下方是 2px 墨水色底線，像帳簿的欄位標題。

## Do's and Don'ts

- Do 用米白紙當底色，純白只給卡片和數字鍵。
- Do 用細線和紙的深淺表示層次。
- Do 讓墨水色一個畫面只出現在一個主要動作上。
- Don't 加重陰影或漸層，紙不會發光。
- Don't 用鮮豔的飽和色；小類色和金額色都是帶灰的傳統色。
- Don't 讓朱紅出現在金額和錯誤以外的地方，否則支出就不再醒目。

## 對應 Ledger 主題變數

| Ledger 變數 | 這份方案 |
|---|---|
| `--background` | `background` |
| `--card` | `surface` |
| `--popover` | `background` |
| `--secondary`、`--muted` | `surface-sunken` |
| `--accent` | `surface-sunken` |
| `--border`、`--input` | `hairline` |
| `--foreground` | `ink` |
| `--muted-foreground` | `ink-muted` |
| `--primary` / `--primary-foreground` | `primary` / `on-primary` |
| `--ring` | `ring` |
| `--expense` / `--income` | `expense` / `income` |
| `--destructive` | `destructive` |
| `--radius` | 0.375rem（6px） |
