# 前端（PWA）

React 19 + Tailwind CSS v4 + shadcn/ui（Base UI 版），理由見 [ADR-0004](../docs/adr/0004-react-shadcn-base-ui.md)。圖示用 Remix Icon（`@remixicon/react`），一律用線條版（`Ri…Line`）；小類圖示的代號和 Remix 圖示的對照在 `src/icons.tsx`。

## 指令

都在 repo 根目錄執行：

- `npm run dev`：建置前端並用 `wrangler dev` 連同 API 一起跑。
- `npm run dev:web`：只跑 Vite（熱更新），API 轉給另外開著的 `wrangler dev`。
- `npm run build:web`、`npm run typecheck`、`npm test`。

## 組件

- shadcn/ui 的設定在根目錄的 `components.json`，組件放在 `web/src/components/ui/`，以 `@/components/ui/...` 匯入。
- **新增組件一律用 shadcn CLI**，在 repo 根目錄執行：

  ```bash
  npx shadcn add <component>
  ```

  CLI 已裝在 devDependencies，靠根目錄的 `tsconfig.json` 解析 `@/` 別名。
- **不手刻同功能的組件。** shadcn/ui 有的（按鈕、分頁、輸入框、切換群組⋯⋯）就用它；要改外觀時用 `className` 覆寫，或直接改 `components/ui/` 裡的原始碼。計算機、小類圖示格這類記帳 App 特有的版面，用這些組件組合出來。
- **底部面板一律用 Drawer**（`@/components/ui/drawer`，底層是 Base UI 的 Drawer）。
- 版面一律用 Tailwind class 寫在組件裡。`styles.css` 只放主題變數和全域必要的樣式（例如 safe area 的 `page` 容器）。

## 顏色：只能用主題變數

之後的自訂配色和淺色主題（#19）是在執行時改寫主題變數來切換的，所以：

- 組件和頁面裡的顏色**只能用主題變數**產生的 Tailwind 色彩名稱，例如 `bg-background`、`text-muted-foreground`、`bg-primary`、`text-expense`。
- **不能寫死色碼**（`#f87171`、`rgb(...)`、`oklch(...)`），也**不能用 Tailwind 內建色票**（`bg-zinc-900`、`text-red-400`、`bg-black/10`）。
- 唯一例外是小類圖示的顏色：它是 API 帶來的資料，用 inline style 套上。
- 需要新顏色時，先在 `styles.css` 新增主題變數：`:root`（淺色）和 `.dark`（深色）各給一個值，再到 `@theme inline` 對應成 `--color-*`。
- `src/theme.test.ts` 會掃描 `src/` 底下的 `.ts`、`.tsx`，出現色碼或內建色票就會失敗。

### 主題變數在哪裡改

全部在 `web/src/styles.css`：

| 區塊 | 用途 |
| --- | --- |
| `:root` | 淺色主題（目前是 shadcn/ui 的預設值） |
| `.dark` | 深色主題，也是預設：`index.html` 的 `<html>` 帶著 `class="dark"` |
| `@theme inline` | 把變數對應成 Tailwind 色彩名稱，另外還有字型、圓角、陰影 |

除了 shadcn/ui 的標準變數，Ledger 自己加了：

| 變數 | Tailwind 名稱 | 用途 |
| --- | --- | --- |
| `--expense` | `expense` | 支出金額 |
| `--income` | `income` | 收入金額 |
| `--category` / `--category-foreground` | `category` / `category-foreground` | 小類圖示的預設底色（API 沒給顏色時）和圖示顏色 |
| `--overlay` | `overlay` | Drawer 等浮層後面的遮罩 |

深色主題中，強調色（金黃色）是 `--primary`，表面色是 `--card`，次一層的表面和分隔線是 `--secondary`、`--muted`、`--border`。
