---
version: alpha
name: Ledger · 原生 iOS
description: |
  讓加到 iPhone 主畫面的 PWA 看起來像系統內建的 App：分組的圓角清單、系統藍、
  17px 內文、深淺色跟著系統切換。不追求個性，追求「好像本來就在手機裡」。
colors:
  primary: "#007aff"
  on-primary: "#ffffff"
  primary-pressed: "#0062cc"
  background: "#f2f2f7"
  surface: "#ffffff"
  surface-raised: "#ffffff"
  surface-high: "#e5e5ea"
  ink: "#000000"
  ink-muted: "#6c6c70"
  ink-faint: "#aeaeb2"
  hairline: "#c6c6c8"
  expense: "#d70015"
  income: "#1b7a33"
  destructive: "#ff3b30"
  ring: "#007aff"
  overlay: "rgba(0, 0, 0, 0.4)"
  background-dark: "#000000"
  surface-dark: "#1c1c1e"
  surface-raised-dark: "#1c1c1e"
  surface-high-dark: "#2c2c2e"
  ink-dark: "#ffffff"
  ink-muted-dark: "#98989f"
  hairline-dark: "#38383a"
  primary-dark: "#0a84ff"
  expense-dark: "#ff6961"
  income-dark: "#30d158"
  cat-food: "#ff9500"
  cat-shopping: "#ff2d55"
  cat-fun: "#af52de"
  cat-transport: "#007aff"
  cat-living: "#30b0c7"
  cat-learning: "#34c759"
  cat-health: "#ff3b30"
  cat-digital: "#5ac8fa"
  cat-other: "#8e8e93"
typography:
  large-title:
    fontFamily: -apple-system
    fontSize: 34px
    fontWeight: 700
    lineHeight: 1.2
    letterSpacing: 0.01em
  amount-display:
    fontFamily: -apple-system
    fontSize: 34px
    fontWeight: 600
    lineHeight: 1.2
    fontFeature: '"tnum"'
  keypad-key:
    fontFamily: -apple-system
    fontSize: 28px
    fontWeight: 400
    lineHeight: 1
    fontFeature: '"tnum"'
  headline:
    fontFamily: -apple-system
    fontSize: 17px
    fontWeight: 600
    lineHeight: 1.3
  body:
    fontFamily: -apple-system
    fontSize: 17px
    fontWeight: 400
    lineHeight: 1.3
  footnote:
    fontFamily: -apple-system
    fontSize: 13px
    fontWeight: 400
    lineHeight: 1.35
  section-header:
    fontFamily: -apple-system
    fontSize: 13px
    fontWeight: 400
    lineHeight: 1.35
    letterSpacing: 0.02em
rounded:
  sm: 6px
  md: 10px
  lg: 12px
  xl: 16px
  full: 9999px
spacing:
  unit: 4px
  gutter: 16px
  inset-group: 16px
  gap-keypad: 8px
  row-height: 44px
  key-height: 60px
  header-height: 44px
components:
  button-primary:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.lg}"
    height: 50px
  button-plain:
    backgroundColor: "transparent"
    textColor: "{colors.primary}"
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
  grouped-list:
    backgroundColor: "{colors.surface}"
    rounded: "{rounded.md}"
  list-row:
    backgroundColor: "{colors.surface}"
    textColor: "{colors.ink}"
    height: "{spacing.row-height}"
    padding: 16px
  segmented-control:
    backgroundColor: "{colors.surface-high}"
    textColor: "{colors.ink}"
    rounded: "{rounded.md}"
  category-cell-selected:
    backgroundColor: "{colors.surface-high}"
    textColor: "{colors.ink}"
    rounded: "{rounded.lg}"
  fab:
    backgroundColor: "{colors.primary}"
    textColor: "{colors.on-primary}"
    rounded: "{rounded.full}"
    size: 56px
  sheet:
    backgroundColor: "{colors.background}"
    rounded: "{rounded.xl}"
---

# 原生 iOS

## Overview

PWA 加到 iPhone 主畫面後，最舒服的狀態是**看不出它是網頁**。原生 iOS 方案直接借用 iPhone 系統 App（設定、備忘錄、錢包）的視覺語言：灰色的分組背景上放白色的圓角清單、系統藍的文字按鈕、17px 的內文、大標題、分段控制項。深淺色完全跟著系統切換。

感覺是**熟悉、可靠、不打擾**。五個方案裡學習成本最低，但也最沒有自己的個性。

**參考**：Apple（單一的動作藍、內文 17px 而不是 16px、膠囊只給「動作」、按下時縮小）、Uber（超級 App 的黑白清楚感、所有互動元素一致的形狀）、Spotify（App 內清單的密度和層次）、Airbnb（單一品牌色、大量留白）。顏色取自 Apple 公開的 iOS 系統色。

## Colors

- **系統藍（primary `#007aff`，深色 `#0a84ff`）**：唯一的動作色。大部分動作是「藍色文字」而不是藍色按鈕，只有 OK 和＋記一筆是實心藍。
- **分組背景**：淺色是 `#f2f2f7` 灰底配白色清單，深色是純黑底配 `#1c1c1e` 清單，和 iPhone 設定 App 一樣。
- **分隔線**：`hairline`，從清單左邊內縮到文字開頭的位置，不貫穿整列。
- **金額**：支出用 iOS 的系統紅、收入用系統綠（淺色模式用較深的版本，文字對比才夠）。
- **對比要注意**：系統藍上的白字只有約 4:1（深色模式約 3.6:1），iOS 自己也是這樣，所以只放在 17px 以上的粗體字或大號數字上（OK 按鈕的 28px 字沒問題）。如果要讓一般大小的按鈕文字也達到 4.5:1，淺色模式的主要按鈕改用較深的 `#0066cc`。
- **小類色**（`cat-*`）：直接用 iOS 系統色（橘、粉紅、紫、藍、青、綠、紅、淺藍、灰），和系統 App 的圖示一致。

## Typography

iPhone 上用 San Francisco 和蘋方，Windows 上自動退回系統字型。照 iOS 的文字層級：

- **large-title**（34px／700）：頁面最上方的大標題（「2026 年 10 月」），往下捲時縮到標題列。
- **body**（17px）：清單的品項名稱、輸入框，比網頁常見的 16px 大一點，這是 iOS 的閱讀節奏。
- **footnote**（13px）：日期和小類的說明列。
- **section-header**（13px）：清單分組上方的灰色小標題，例如「10/21（三）· −177」。

## Layout

- 標題列 44px，下面接大標題。
- 首頁：每天一組**內縮的分組清單**（左右各留 16px、10px 圓角），組上方是 `section-header`。每列至少 44px 高。
- 記帳頁：上方用**分段控制項**切換支出／收入／轉帳；數字鍵像 iOS 計算機一樣大，每格 60px。
- 底部面板用 iOS 的 sheet 樣式：從底部滑出、頂角 16px、上緣有一條灰色的拖曳把手。

## Elevation & Depth

**不用陰影**，靠「灰底上的白清單」表示層次；深色模式靠「純黑底上的深灰清單」。sheet 出現時，後面的畫面蓋一層 40% 黑色遮罩。按鈕按下時微微縮小（scale 0.97），是唯一的動態回饋。

## Shapes

和 iOS 一致：清單和數字鍵 10px、按鈕 12px、sheet 頂角 16px、＋記一筆和小類圖示是正圓。小類圖示也可以改成 iOS 設定 App 那種圓角方形（29px、7px 圓角）。

## Components

- **按鈕**：主要按鈕是 50px 高的實心藍、12px 圓角；其他動作一律是**藍色文字按鈕**（`button-plain`），例如「取消」「編輯」。
- **分段控制項**：支出／收入／轉帳，灰色軌道、選中的那段是白色浮起的膠囊。
- **分組清單**：交易列、帳戶、設定都用同一種清單；左邊小類圖示、中間品項和說明、右邊金額和 `›`。
- **數字鍵**：白色 10px 圓角方塊、28px 細數字；OK 是藍色。
- **sheet**：所有底部面板，頂端有拖曳把手。

## Do's and Don'ts

- Do 大部分動作用藍色文字，只有一個主要動作用實心藍按鈕。
- Do 清單每列至少 44px 高，手指好按。
- Do 深淺色跟著系統切換，兩邊都要看過。
- Don't 自己發明 iOS 已經有的元件樣式（分段控制項、清單、sheet）。
- Don't 加陰影或漸層，iOS 的層次靠底色。
- Don't 用系統藍以外的顏色當按鈕。

## 對應 Ledger 主題變數

| Ledger 變數 | 這份方案 |
|---|---|
| `--background` | `background` |
| `--card` | `surface` |
| `--popover` | `background`（sheet 用分組底色） |
| `--secondary`、`--muted`、`--accent` | `surface-high` |
| `--border`、`--input` | `hairline` |
| `--foreground` | `ink` |
| `--muted-foreground` | `ink-muted` |
| `--primary` / `--primary-foreground` | `primary` / `on-primary` |
| `--ring` | `ring` |
| `--expense` / `--income` | `expense` / `income` |
| `--destructive` | `destructive` |
| `--radius` | 0.625rem（10px） |
