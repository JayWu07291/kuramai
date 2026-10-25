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

## 離線和安裝

- **同步模組**（`src/sync/sync.ts`）不依賴任何畫面元件。新增、修改和刪除交易先寫進 IndexedDB 的 outbox，畫面立刻更新，再依序送到 API；網路錯誤或 5xx 用指數退避（1、2、4⋯⋯最多 60 秒）重試，新增重送沿用同一個 UUID，伺服器靠它去重。4xx 不重送，連同同一筆後面還排著的變更（它們接在被拒絕的那次後面）從 outbox 移除並跳出提示。別台已經刪掉的交易回 404，也走這條路。
- **衝突**：修改和刪除帶著排入當時的 `version`。收到 409 時，同步模組把那筆和同一筆後面還排著的變更移出 outbox，存成衝突（重新整理後仍在），並通知 `subscribeConflicts` 的訂閱者，本機版本取最後一次的變更。`resolve(id, "local")` 用伺服器目前的 `version` 重新排入，`resolve(id, "server")` 直接丟棄。畫面是 `ConflictDrawer`（`src/components/conflict-drawer.tsx`），兩版並排，選了才能關。
- **讀取**用 `sync.cached(key, load, show)`：先顯示 IndexedDB 裡上次載入的資料，再向 API 更新；離線時有快取就只顯示快取。首頁、記帳頁的分類和常用品項都走這條路。
- 整個 App 共用的同步模組在 `src/offline.ts`：打開 App 和重新連線時接著送出，`usePendingChanges()` 給首頁顯示排隊中的變更和筆數，`useConflicts()` 給衝突面板。
- 編輯頁用 `loadTransaction()`：還有排隊中的修改時用修改後的樣子，否則向 API 讀；離線讀不到時用首頁透過 `history.state` 帶過來的那筆。
- `vite-plugin-pwa` 產生 service worker（預先快取 App 外殼，`/api` 不快取）和 manifest。圖示在 `public/`。

## 設計語言：帳本紙

設計規則只有一個來源：Claude Design 上的 [Ledger 設計系統](https://claude.ai/artifact/QGDPoYMp9TDNWiGEaYJjsw)。設計原則、token、字級、圓角和每個畫面的規格（記帳頁、首頁、帳戶頁）都寫在那裡，repo 不另外放設計文件。

- 平滑圓角的做法：用 `@/components/squircle` 的 `useSquircle(radius)`，選中框和聚焦框用 `<SquircleRing>`，理由見 ADR-0005。
- 帳本紙的共用外觀在 `@/components/paper`（PaperCard、PaperInput、PaperButton、Sheet、SheetAction、ChoiceToggle），頁面先用這些。

## 顏色：只能用主題變數

設定頁的預設主題、深淺色和自訂顏色（#19）是在執行時改寫主題變數來切換的，所以：

- 組件和頁面裡的顏色**只能用主題變數**產生的 Tailwind 色彩名稱，例如 `bg-background`、`text-muted-foreground`、`bg-primary`、`text-expense`。
- **不能寫死色碼**（`#f87171`、`rgb(...)`、`oklch(...)`），也**不能用 Tailwind 內建色票**（`bg-zinc-900`、`text-red-400`、`bg-black/10`）。
- 唯一例外是小類圖示的顏色：它是 API 帶來的資料，用 inline style 套上。
- 需要新顏色時，先在 `styles.css` 新增主題變數：`:root`（淺色）和 `.dark`（深色）各給一個值，再到 `@theme inline` 對應成 `--color-*`。如果它要跟著預設主題換，也要加進 `src/palette-presets.json` 的每一套主題，並在 `src/palette.ts` 的 `resolve` 裡算出來。
- `src/theme.test.ts` 會掃描 `src/` 底下的 `.ts`、`.tsx`，出現色碼或內建色票就會失敗。
- `src/design.test.ts` 會掃描 `src/` 底下的 `.ts`、`.tsx`（shadcn/ui 的 `components/ui/` 除外），檢查帳本紙的其他規則：
  - 字級只能用 `text-xs`、`text-sm`、`text-base`、`text-[22px]`、`text-[28px]`。
  - 字重只能用 `font-normal`、`font-semibold`。
  - `pages/` 不能直接 import `@/components/ui/drawer`、`@/components/ui/input`，要用 `@/components/paper` 的 `Sheet`、`PaperInput`。

### 主題變數在哪裡改

全部在 `web/src/styles.css`：

| 區塊 | 用途 |
| --- | --- |
| `:root` | 帳本紙淺色主題，也是預設 |
| `.dark` | 帳本紙深色主題：`<html>` 加上 `class="dark"` 時套用 |
| `@theme inline` | 把變數對應成 Tailwind 色彩名稱，另外還有字型、圓角、陰影 |

除了 shadcn/ui 的標準變數，Ledger 自己加了：

| 變數 | Tailwind 名稱 | 用途 |
| --- | --- | --- |
| `--expense` | `expense` | 支出金額 |
| `--income` | `income` | 收入金額 |
| `--rule` | `rule` | 較深的格線：記帳頁第一列下方、首頁每天卡片的日期列下方 |
| `--category` / `--category-foreground` | `category` / `category-foreground` | 小類圖示的預設底色（API 沒給顏色時）和圖示顏色 |
| `--overlay` | `overlay` | Drawer 等浮層後面的遮罩 |

### 配色（設定頁）

- `src/palette-presets.json`：五套預設主題（帳本紙、海藍、森綠、玫瑰、OLED 純黑）的色碼。帳本紙要和 `styles.css` 一模一樣（`palette.test.ts` 會檢查），JavaScript 套用前的畫面才不會閃。
- `src/palette.ts`：預設主題 + 自訂顏色 + 深淺色模式 → 實際套用的變數，純計算，有單元測試。
- `src/palette-store.ts`：設定存在 localStorage（`ledger.palette`），寫成 `<html>` 的 inline style；跟隨系統時監聽 `prefers-color-scheme`；換配色時加上 `palette-switching` class 暫時關掉 transition。甜甜圈和 Toaster 用 `usePalette()` 跟著換。
- `index.html` 的 inline script：在第一個畫面之前套用 `ledger.paletteBoot` 存的快照（`bootSnapshot()`），`palette-boot.test.ts` 會實際跑它。

強調色（藍黑墨水）是 `--primary`；`--accent` 是選中狀態的淺藍底，不是強調色。小類的預設顏色是資料（migration `0002_paper_category_colors.sql`），不是主題變數。
