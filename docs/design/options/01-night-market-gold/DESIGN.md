---
version: alpha
name: Ledger · 夜市金
description: |
  深色優先的記帳介面：近黑的底色分三層往上疊，唯一的強調色是一道明亮的金黃，
  只留給「記一筆」和「OK」。是 Ledger 目前配色的進化版，層次更分明、黃色更純。
colors:
  primary: "#fcd535"
  on-primary: "#181a20"
  primary-pressed: "#f0b90b"
  background: "#0b0e11"
  surface: "#181a20"
  surface-raised: "#1e2329"
  surface-high: "#2b3139"
  ink: "#eaecef"
  ink-muted: "#929aa5"
  ink-faint: "#5e6673"
  hairline: "#2b3139"
  expense: "#f6465d"
  income: "#2ebd85"
  destructive: "#f6465d"
  ring: "#fcd535"
  overlay: "rgba(0, 0, 0, 0.6)"
  background-light: "#ffffff"
  surface-light: "#fafafa"
  surface-raised-light: "#ffffff"
  surface-high-light: "#f5f5f5"
  ink-light: "#181a20"
  ink-muted-light: "#5e6673"
  hairline-light: "#eaecef"
  expense-light: "#d9304e"
  income-light: "#027a50"
  cat-food: "#f0b90b"
  cat-shopping: "#e8618c"
  cat-fun: "#8e6bf5"
  cat-transport: "#3d8bfd"
  cat-living: "#2dbdb6"
  cat-learning: "#2ebd85"
  cat-health: "#f6465d"
  cat-digital: "#1fb6e0"
  cat-other: "#848e9c"
typography:
  amount-display:
    fontFamily: system-ui
    fontSize: 36px
    fontWeight: 600
    lineHeight: 1.2
    fontFeature: '"tnum"'
  keypad-key:
    fontFamily: system-ui
    fontSize: 24px
    fontWeight: 500
    lineHeight: 1
    fontFeature: '"tnum"'
  page-title:
    fontFamily: system-ui
    fontSize: 18px
    fontWeight: 700
    lineHeight: 1.4
  body:
    fontFamily: system-ui
    fontSize: 16px
    fontWeight: 400
    lineHeight: 1.5
  label:
    fontFamily: system-ui
    fontSize: 14px
    fontWeight: 600
    lineHeight: 1.4
  caption:
    fontFamily: system-ui
    fontSize: 13px
    fontWeight: 400
    lineHeight: 1.4
  amount-row:
    fontFamily: system-ui
    fontSize: 16px
    fontWeight: 600
    lineHeight: 1.4
    fontFeature: '"tnum"'
rounded:
  sm: 4px
  md: 8px
  lg: 12px
  xl: 16px
  full: 9999px
spacing:
  unit: 4px
  gutter: 16px
  gap-keypad: 8px
  gap-row: 12px
  key-height: 56px
  header-height: 56px
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.md}"
    height: 48px
  button-primary-pressed:
    backgroundColor: "{colors.primary-pressed}"
  keypad-key:
    backgroundColor: "{colors.surface-high}"
    textColor: "{colors.ink}"
    typography: "{typography.keypad-key}"
    rounded: "{rounded.lg}"
    height: "{spacing.key-height}"
  keypad-ok:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.lg}"
  entry-panel:
    backgroundColor: "{colors.surface-raised}"
    rounded: "{rounded.xl}"
  category-cell-selected:
    backgroundColor: "{colors.surface-high}"
    textColor: "{colors.ink}"
    rounded: "{rounded.lg}"
  transaction-row:
    backgroundColor: "{colors.background}"
    textColor: "{colors.ink}"
    padding: 12px
  fab:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.full}"
    size: 56px
  drawer:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.xl}"
  badge-estimate:
    backgroundColor: "{colors.surface-high}"
    textColor: "{colors.primary}"
    rounded: "{rounded.sm}"
---

# 夜市金

## Overview

晚上回家打開手機記今天花了多少：畫面是一塊安靜的黑，只有一個地方在發光。夜市金以 Ledger 現在的深色金黃為基礎，往「交易所級」的清楚度推進：底色、面板、按鍵三層表面一眼分得出來，數字永遠等寬對齊，強調色只出現在「這一下就記好」的那顆按鈕上。

感覺是**俐落、專注、帶一點夜晚的溫度**。不是炫技的深色，而是讓數字成為主角的深色。

**參考**：Binance（黃色只給主要動作、黃底深字、近黑三層表面、數字用等寬字）、Spotify（介面退到內容後面、層次靠亮度而不是陰影）、ClickHouse（近黑配電光黃）、1win（深色上重字重的數字）。

## Colors

- **金黃（primary `#fcd535`）**：整個系統唯一的強調色。只用在 OK、＋記一筆、選中狀態的外框和焦點外框。上面一律放深色字 `on-primary`，對比約 12:1。按下時換成較深的 `primary-pressed`。
- **四層表面**：`background`（頁面）→ `surface`（Drawer、浮層）→ `surface-raised`（記帳頁下方的輸入面板、卡片）→ `surface-high`（數字鍵、選中的小類、Badge 底）。每一層比上一層亮一階，取代陰影。
- **文字三階**：`ink` 主要文字、`ink-muted` 說明列和 placeholder、`ink-faint` 只給停用狀態。
- **金額**：支出 `expense`（紅）、收入 `income`（綠）。這兩個顏色只用在金額文字和很小的標記上，不填滿卡片或按鈕。刪除和錯誤也用紅色，但永遠搭配文字說明。
- **小類色**（`cat-*`）：九個大類的預設顏色，飽和度一致；黃色系的飲食刻意用較深的 `#f0b90b`，避免和強調色撞在一起。
- **淺色主題**（`*-light`）：白底、淺灰表面，金黃按鈕和深色字維持不變。

## Typography

只用系統字型（iPhone 蘋方、Windows 微軟正黑體）。字重拉開層次：標題 700、按鈕和金額 600、內文 400。

- **amount-display**（36px／600）：記帳頁輸入中的金額，是整頁最大的字。
- **keypad-key**（24px／500）：數字鍵。
- **amount-row**（16px／600）：交易列右側的金額，比品項名稱粗一階，掃一眼就看到錢。
- 所有數字開啟等寬數字（`tnum`），金額才會上下對齊。

## Layout

- 手機優先，內容最寬 560px，左右留白 16px，並避開瀏海和 Home 指示條。
- 記帳頁：上方小類格可捲動，下方固定 `entry-panel`；數字鍵 4 欄、每列 56px、間距 8px，OK 佔右側整欄。
- 首頁：月份彙總在上，交易依交易日分組，每天一個小標題列（日期＋當日合計）。

## Elevation & Depth

**不用陰影。** 深度完全靠表面亮度：越往上疊的元素越亮。唯一例外是浮動的＋記一筆按鈕，用一層很淡的黑色光暈讓它浮在列表上。Drawer 出現時，背後蓋 60% 的黑色遮罩。

## Shapes

中等圓角，比 Ledger 現在收斂：按鈕和輸入框 8px、數字鍵和小類格 12px、面板頂角和 Drawer 16px、Badge 4px。只有＋記一筆和小類圖示是正圓。

## Components

- **按鈕**：主要按鈕金底深字、8px 圓角、48px 高；次要按鈕用 `surface-high` 底；一個畫面只有一個金色按鈕。
- **數字鍵**：`surface-high` 方塊、24px 數字；OK 是金色長條。按下時亮度提高一階。
- **小類格**：未選中是透明底，選中時 `surface-high` 底加 2px 金色外框。
- **交易列**：小類圖示、品項和說明列、金額；列與列之間用 `hairline` 細線。支出金額前面加「−」。
- **Badge**：「估算」用 `surface-high` 底、金色字。
- **Tabs**：支出／收入／轉帳放在 `surface-high` 的軌道上，選中的分頁用 `surface-raised` 底和 `ink` 文字。

## Do's and Don'ts

- Do 一個畫面只用一次金黃，給最重要的那個動作。
- Do 所有數字都用等寬數字，金額靠右對齊。
- Do 用表面亮度表示層次，不加陰影。
- Don't 用金黃當大面積底色或內文顏色。
- Don't 把支出紅和收入綠拿來填滿卡片或按鈕；它們只出現在金額和小標記上。
- Don't 在同一個畫面混用 8px 和 16px 以外的按鈕圓角。

## 對應 Ledger 主題變數

| Ledger 變數 | 這份方案 |
|---|---|
| `--background` | `background` |
| `--card` | `surface-raised` |
| `--popover` | `surface` |
| `--secondary`、`--muted`、`--accent` | `surface-high` |
| `--border`、`--input` | `hairline` |
| `--foreground` | `ink` |
| `--muted-foreground` | `ink-muted` |
| `--primary` / `--primary-foreground` | `primary` / `on-primary` |
| `--ring` | `ring` |
| `--expense` / `--income` | `expense` / `income` |
| `--destructive` | `destructive` |
| `--radius` | 0.5rem（8px） |
