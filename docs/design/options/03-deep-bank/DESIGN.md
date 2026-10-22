---
version: alpha
name: Ledger · 深海銀行
description: |
  像數位銀行 App 的深色介面：帶一點藍紫的近黑底、鈷藍紫的主要動作、膠囊形按鈕，
  九個大類用一組飽和度一致的鮮豔色，讓每一筆帳一眼就看得出花在哪裡。
colors:
  primary: "#5b62f0"
  on-primary: "#ffffff"
  primary-pressed: "#494fdf"
  background: "#0b0b12"
  surface: "#14151d"
  surface-raised: "#1b1c26"
  surface-high: "#262838"
  ink: "#f4f5fa"
  ink-muted: "#9a9cb0"
  ink-faint: "#5f6178"
  hairline: "rgba(255, 255, 255, 0.08)"
  expense: "#ff6b7a"
  income: "#3ddc97"
  destructive: "#ff5a6a"
  ring: "#8a90ff"
  overlay: "rgba(5, 5, 12, 0.7)"
  background-light: "#f6f7fb"
  surface-light: "#ffffff"
  surface-raised-light: "#ffffff"
  surface-high-light: "#eceef6"
  ink-light: "#191c1f"
  ink-muted-light: "#5c6070"
  hairline-light: "#e2e3ec"
  primary-light: "#494fdf"
  expense-light: "#d6304a"
  income-light: "#087a51"
  cat-food: "#ff9f1c"
  cat-shopping: "#ff4d8d"
  cat-fun: "#a66cff"
  cat-transport: "#3d9bff"
  cat-living: "#00c2a8"
  cat-learning: "#7ed957"
  cat-health: "#ff5a6a"
  cat-digital: "#22c3ee"
  cat-other: "#8b8fa8"
typography:
  amount-display:
    fontFamily: system-ui
    fontSize: 40px
    fontWeight: 600
    lineHeight: 1.1
    letterSpacing: -0.02em
    fontFeature: '"tnum"'
  balance-hero:
    fontFamily: system-ui
    fontSize: 32px
    fontWeight: 600
    lineHeight: 1.15
    letterSpacing: -0.02em
    fontFeature: '"tnum"'
  keypad-key:
    fontFamily: system-ui
    fontSize: 26px
    fontWeight: 500
    lineHeight: 1
    fontFeature: '"tnum"'
  page-title:
    fontFamily: system-ui
    fontSize: 20px
    fontWeight: 700
    lineHeight: 1.3
  body:
    fontFamily: system-ui
    fontSize: 16px
    fontWeight: 500
    lineHeight: 1.45
  label:
    fontFamily: system-ui
    fontSize: 15px
    fontWeight: 600
    lineHeight: 1.3
  caption:
    fontFamily: system-ui
    fontSize: 13px
    fontWeight: 400
    lineHeight: 1.4
rounded:
  sm: 8px
  md: 12px
  lg: 20px
  xl: 28px
  full: 9999px
spacing:
  unit: 4px
  gutter: 16px
  gap-keypad: 10px
  gap-row: 14px
  key-height: 60px
  header-height: 56px
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.full}"
    height: 52px
  button-primary-pressed:
    backgroundColor: "{colors.primary-pressed}"
  button-secondary:
    backgroundColor: "{colors.surface-high}"
    textColor: "{colors.ink}"
    rounded: "{rounded.full}"
  keypad-key:
    backgroundColor: "transparent"
    textColor: "{colors.ink}"
    typography: "{typography.keypad-key}"
    rounded: "{rounded.full}"
    height: "{spacing.key-height}"
  keypad-ok:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.lg}"
  summary-card:
    backgroundColor: "{colors.surface-raised}"
    rounded: "{rounded.lg}"
    padding: 20px
  category-cell-selected:
    backgroundColor: "{colors.surface-high}"
    textColor: "{colors.ink}"
    rounded: "{rounded.md}"
  transaction-row:
    backgroundColor: "{colors.surface-raised}"
    textColor: "{colors.ink}"
    padding: 14px
  fab:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.full}"
    size: 60px
  drawer:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.xl}"
  chip:
    backgroundColor: "{colors.surface-high}"
    textColor: "{colors.ink}"
    rounded: "{rounded.full}"
---

# 深海銀行

## Overview

讓 Ledger 看起來像一個正式的數位銀行 App。深色底帶一點藍紫，主要動作是鈷藍紫的膠囊按鈕，首頁最上面是一張大大的月結餘卡片。九個大類各有一個鮮豔的顏色，交易列表像一排彩色的標記，一眼就看得出這個月錢都花到哪裡。

感覺是**專業、可信任、有科技感**。適合希望記帳 App 看起來和網銀一樣正式的人。

**參考**：Revolut（黑底配鈷紫、膠囊按鈕、卡片 12～20px 圓角、一整組飽和度一致的輔助色只給插圖和圖示）、Mercury（深藍紫的夜色世界、靛藍膠囊按鈕）、Coinbase（每個主要按鈕都是膠囊、數字用等寬字、只有一層陰影）、Stripe（靛紫主色、精緻的字重）、Linear（極深的近黑底、層次靠細微的亮度差）。

## Colors

- **鈷藍紫（primary `#5b62f0`）**：唯一的動作色，白字放在上面對比約 4.7:1。焦點外框用更亮的 `#8a90ff`。
- **帶紫的深色表面**：`background` → `surface`（Drawer）→ `surface-raised`（卡片、交易列）→ `surface-high`（次要按鈕、選中狀態、Chip）。
- **分隔線**：用 8% 透明的白色，而不是實色，讓表面看起來連成一片。
- **金額**：支出 `expense`（亮珊瑚紅）、收入 `income`（薄荷綠），只用在金額文字上。
- **小類色**（`cat-*`）：九個高飽和、亮度相近的顏色，只用在小類圖示和統計圖表；**不能拿來當按鈕顏色**，按鈕永遠是鈷藍紫或中性色。
- **淺色主題**（`*-light`）：淡灰藍底、白卡片，主色改成較深的 `#494fdf`，白字對比才夠。

## Typography

只用系統字型，整體字重比其他方案重一階（內文 500、按鈕 600），標題和大數字加一點負字距，看起來更緊實。

- **balance-hero**（32px）：首頁月結餘卡片上的大數字。
- **amount-display**（40px）：記帳頁輸入中的金額，是全 App 最大的字。
- **keypad-key**（26px）：數字鍵，數字本身就是按鈕，不另外畫底色。

## Layout

- 首頁最上方是一張 `summary-card`：月支出、月收入、月結餘，下方才是交易列表。
- 交易列是一張張圓角卡片疊在一起（每天一組，組內 1px 間隔），不是用線分隔的清單。
- 記帳頁的數字鍵沒有底色，數字直接放在面板上，按下時出現圓形的高亮；OK 是一個大圓角的鈷紫方塊。

## Elevation & Depth

深度靠表面亮度，再加上**一層**陰影：只有浮動的＋記一筆按鈕和 Drawer 有柔和的深色陰影。卡片之間不加陰影。

## Shapes

大圓角、膠囊形：所有按鈕和 Chip 都是膠囊；卡片 20px；Drawer 頂角 28px；小類格 12px。數字鍵按下時的高亮是正圓。

## Components

- **按鈕**：主要按鈕是鈷紫膠囊、52px 高；次要按鈕是 `surface-high` 膠囊。
- **月結餘卡片**：`surface-raised` 底、20px 內距，三個數字並排，結餘最大。
- **數字鍵**：透明底、26px 數字、按下時出現正圓高亮；OK 是鈷紫的大圓角方塊。
- **小類格**：選中時 `surface-high` 底加 2px 鈷紫外框。
- **交易列**：`surface-raised` 卡片，每天一組。
- **Chip**：付款帳戶、付款方式、標籤都用膠囊 Chip，選中時換成鈷紫底白字。

## Do's and Don'ts

- Do 讓所有可以按的東西都是膠囊或正圓。
- Do 把小類色留給圖示和圖表，讓列表一眼看出花費類型。
- Do 一個畫面只放一個鈷紫的主要按鈕。
- Don't 用小類色當按鈕或卡片底色。
- Don't 在卡片上加陰影，只有浮動按鈕和 Drawer 可以有。
- Don't 用細字（300 以下）；這套系統的字重偏重。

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
| `--radius` | 0.75rem（12px），按鈕另外用 9999px |
