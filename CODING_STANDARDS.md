# Coding standards

審查時讀這份。這裡只放要靠判斷、工具擋不下來的規則；型別、測試、PR body 的 `Closes #N` 由 CI 檢查。名詞以 `GLOSSARY.md` 為準，畫面規則見 `docs/agents/ui-changes.md`。

## D1 寫入

- **先讀再寫要在同一個 batch 裡**：寫入要用到的值（金額、版本、分錄）如果在 `db.batch` 之前讀，讀完到寫入之間可能被別的請求改掉。改成在 batch 的語句裡用 SQL 讀（例如 `removeFromMonthlySummary` 用 `INSERT … SELECT` 讀分錄），或放一個會讓整個 batch 失敗的 guard（例如 `guardVersion`）。只有同一個請求內不會變的值可以先讀。
  - guard 要逐筆比對寫入用到的值：把每一筆的 id、金額、版本等串起來比（例如 `fx-cost.ts` 的 `FINGERPRINT`）。比筆數或加總擋不住：一筆刪除加上一筆同金額的新增，或只改匯率、估算標記的修改，加總都不變。
- **動到分錄的寫入一律經過 `ledger-write.ts`**：交易的新增、修改、刪除，現金盤點，期初餘額，都把這次的寫入（表頭、分錄、稽核快照）交給 `writeLedger`，不自己組 batch。guard、月份彙總、稽核紀錄、換匯成本重算和它們的順序只寫在那裡；自己組 batch 漏掉一處，首頁的彙總就會和分錄對不上（例如 a48d554 補算時彙總算了兩次）。新的寫入路徑要過 `ledger-invariants.test.ts`。唯一的例外是補算估算金額（`fillPendingEstimates`）：它是多筆交易的條件式 SQL、沒有 guard，但彙總的 SQL 用 `ledger-write.ts` 的 `addFilledEstimateToSummary`。
- **分錄加總為 0**：寫入前一定經過 `assertBalanced`。四捨五入時正負兩邊用同一個絕對值（見 `estimate`），不要各自進位。

## 交易的欄位

- **新欄位走完整條路**：交易新增一個欄位，要依序經過這幾處，漏掉一處的症狀都不一樣：
  - `validation.ts` 的 `FIELDS` 和 `parseNewTransaction`。
  - `NewCategorized` 或 `NewTransfer`。
  - 讀出的 `Transaction`（`toTransaction`）。
  - 稽核快照（`snapshotOf` 和 `prepareWrite` 的 `after`）。
  - 修改時沿用（`patchedFields`）：漏了的話，只改品項也會把值清掉。
  - 記帳頁的 `previewOf`：漏了的話，離線預覽和伺服器回的不一樣。
  - 記帳頁的 `editEntry`：漏了的話，編輯時帶不回來。
  - 測試用的交易放在 `web/src/test-fixtures.ts`。
- **只有部分交易有值的欄位**（例如 `toAmount`、`homeAmount`）：在稽核快照裡沒有值時不放（`transferSnapshot`、`categorizedSnapshot`），舊交易的稽核紀錄才不會多出欄位。

## 註解和文件

- **本機啟動條件跟著文件走**：改了 `npm run dev` 需要的東西（新的 env 變數、`.dev.vars`、migration、port），同一個 PR 要更新 `docs/agents/browser-verification.md` 的啟動步驟。漏掉的話，照文件做瀏覽器檢查的 agent 會直接撞到錯誤（例如 #49 加了 Access 驗證，沒有 `.dev.vars` 時本機 `/api` 全部回 500）。
- **`#N` 指 GitHub 的 issue 或 PR 號碼**，不是 issue 標題前面的數字。標題前的「14：」是規格裡的工作順序，和號碼常常差 1～2 號（例如 #15 的標題是「14：外幣現金和兌換」）。寫 `#N` 前先用 `gh issue view N` 確認標題對得上。
- 註解用繁體中文，寫「為什麼」和不明顯的限制，密度和附近的程式碼一樣。
