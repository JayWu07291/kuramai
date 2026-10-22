---
version: alpha
name: Ledger · 薄荷清新
description: |
  淺色優先、友善明亮的記帳介面：淡鼠尾草綠的底、白色卡片、萊姆綠的大膠囊按鈕配深色字，
  圓角大、字重重，記帳像在用一個輕鬆的生活 App，而不是在看帳單。
colors:
  primary: "#9fe870"
  on-primary: "#163300"
  primary-pressed: "#8ad35c"
  background: "#eef1ec"
  surface: "#ffffff"
  surface-raised: "#ffffff"
  surface-high: "#e2e8de"
  ink: "#0e0f0c"
  ink-muted: "#5d6458"
  ink-faint: "#9aa293"
  hairline: "#dde3d8"
  expense: "#c8372d"
  income: "#2f7d32"
  destructive: "#c8372d"
  ring: "#163300"
  overlay: "rgba(14, 15, 12, 0.4)"
  background-dark: "#0f120d"
  surface-dark: "#191d16"
  surface-raised-dark: "#191d16"
  surface-high-dark: "#252b20"
  ink-dark: "#eef3ea"
  ink-muted-dark: "#a7b09f"
  hairline-dark: "#2c3326"
  expense-dark: "#ff8a7a"
  income-dark: "#9fe870"
  cat-food: "#ffb74a"
  cat-shopping: "#ff8fb1"
  cat-fun: "#b69cff"
  cat-transport: "#6cb4ff"
  cat-living: "#4fd1c5"
  cat-learning: "#9fe870"
  cat-health: "#ff8a7a"
  cat-digital: "#38c8ff"
  cat-other: "#b8bfb2"
typography:
  amount-display:
    fontFamily: system-ui
    fontSize: 40px
    fontWeight: 800
    lineHeight: 1.1
    letterSpacing: -0.02em
    fontFeature: '"tnum"'
  keypad-key:
    fontFamily: system-ui
    fontSize: 24px
    fontWeight: 600
    lineHeight: 1
    fontFeature: '"tnum"'
  page-title:
    fontFamily: system-ui
    fontSize: 24px
    fontWeight: 800
    lineHeight: 1.25
  body:
    fontFamily: system-ui
    fontSize: 16px
    fontWeight: 500
    lineHeight: 1.5
  label:
    fontFamily: system-ui
    fontSize: 15px
    fontWeight: 700
    lineHeight: 1.3
  caption:
    fontFamily: system-ui
    fontSize: 13px
    fontWeight: 500
    lineHeight: 1.4
rounded:
  sm: 8px
  md: 16px
  lg: 24px
  xl: 32px
  full: 9999px
spacing:
  unit: 4px
  gutter: 16px
  gap-keypad: 8px
  gap-row: 12px
  key-height: 58px
  header-height: 64px
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.full}"
    height: 56px
  button-secondary:
    backgroundColor: "{colors.surface-high}"
    textColor: "{colors.ink}"
    rounded: "{rounded.full}"
  keypad-key:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    typography: "{typography.keypad-key}"
    rounded: "{rounded.md}"
    height: "{spacing.key-height}"
  keypad-ok:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.lg}"
  entry-panel:
    backgroundColor: "{colors.background}"
    rounded: "{rounded.xl}"
  category-cell-selected:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.md}"
  transaction-row:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    padding: 14px
  day-group:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.lg}"
  fab:
    backgroundColor: "{colors.ink}"
    textColor: "{colors.primary}"
    rounded: "{rounded.full}"
    size: 60px
  drawer:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.xl}"
  badge-estimate:
    backgroundColor: "{colors.surface-high}"
    textColor: "{colors.ink}"
    rounded: "{rounded.full}"
---

# 薄荷清新

## Overview

記帳不一定要沉重。薄荷清新把 Ledger 變成一個明亮、友善的生活 App：淡綠灰的底、白色的大圓角卡片、萊姆綠的膠囊按鈕上放深綠色的字。標題字重很重、圓角很大，整體像在用一個輕鬆的健身或待辦 App，**每天打開不會有壓力**。

感覺是**輕鬆、親切、有活力**。適合白天用、想讓記帳習慣更容易持續的人。

**參考**：Wise（萊姆綠配深色字的膠囊按鈕、淺鼠尾草綠底配白卡片、24px 大圓角、標題用很重的字重、品牌綠不拿來表示「成功」）、NerdWallet（個人理財、深綠和薄荷色）、Supabase（清爽的綠白配色）、Starbucks（溫暖的綠色品牌感）、mydealz（高密度清單裡的綠色重點）。

## Colors

- **萊姆綠（primary `#9fe870`）**：唯一的動作色，上面一律放深綠色字 `on-primary`（對比約 9.5:1）。**不能放白字**，萊姆綠太亮。
- **鼠尾草底＋白卡片**：`background` 是淡綠灰，所有內容放在白色的 `surface` 卡片上，靠底色和卡片的差異表示層次。
- **金額**：支出 `expense` 是磚紅、收入 `income` 是深綠。**萊姆綠是品牌色，不拿來表示收入**，避免和按鈕搞混；深色模式下收入才改用萊姆綠，因為深色模式的按鈕底色維持不變、靠位置區分。
- **小類色**（`cat-*`）：一組明亮的粉彩色，配深色圖示。
- **深色模式**（`*-dark`）：深橄欖黑底，萊姆綠按鈕維持不變，依然配深色字。

## Typography

只用系統字型，字重比其他方案都重：標題 800、按鈕 700、內文 500。大字加一點負字距。

- **page-title**（24px／800）：頁面標題，標題列也比較高（64px）。
- **amount-display**（40px／800）：輸入中的金額，粗而圓潤。

## Layout

- 標題列 64px 高，標題靠左、很大。
- 首頁：交易依天分組，每天一張白色大圓角卡片，卡片之間 12px，露出鼠尾草綠的底。
- 記帳頁：數字鍵是白色圓角方塊、OK 是萊姆綠的大方塊；選中的小類直接整格變成萊姆綠。

## Elevation & Depth

**不用陰影**，靠「鼠尾草底上的白卡片」表示層次。浮動的＋記一筆按鈕反過來用深色（`ink` 底、萊姆綠圖示），在淺色畫面上最醒目，不需要陰影。

## Shapes

大圓角、膠囊形：按鈕和 Badge 是膠囊，卡片 24px，數字鍵和小類格 16px，Drawer 頂角 32px。整個系統沒有直角。

## Components

- **按鈕**：主要按鈕是萊姆綠膠囊、深綠字、56px 高；次要按鈕是 `surface-high` 膠囊。
- **數字鍵**：白色 16px 圓角方塊；OK 是萊姆綠 24px 圓角方塊。
- **小類格**：選中時整格萊姆綠、圖示和名稱變深綠。
- **交易列**：放在當天的白色大卡片裡，列與列之間用 `hairline`。
- **＋記一筆**：深色圓形按鈕、萊姆綠的＋。
- **Badge**：膠囊形，`surface-high` 底。

## Do's and Don'ts

- Do 萊姆綠上一律放深綠色字。
- Do 用白卡片放在鼠尾草綠底上表示層次。
- Do 讓所有按鈕都是膠囊形。
- Don't 用萊姆綠表示收入或成功狀態，它只代表「動作」。
- Don't 把萊姆綠放在綠色的底上。
- Don't 用細字或直角，這套系統的語氣是圓潤、有份量的。

## 對應 Ledger 主題變數

| Ledger 變數 | 這份方案 |
|---|---|
| `--background` | `background` |
| `--card` | `surface` |
| `--popover` | `surface` |
| `--secondary`、`--muted`、`--accent` | `surface-high` |
| `--border`、`--input` | `hairline` |
| `--foreground` | `ink` |
| `--muted-foreground` | `ink-muted` |
| `--primary` / `--primary-foreground` | `primary` / `on-primary` |
| `--ring` | `ring` |
| `--expense` / `--income` | `expense` / `income` |
| `--destructive` | `destructive` |
| `--radius` | 1rem（16px），按鈕另外用 9999px |
