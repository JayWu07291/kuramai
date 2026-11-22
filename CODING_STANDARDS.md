# Coding standards

審查時讀這份。這裡只放要靠判斷、工具擋不下來的規則；型別、測試、PR body 的 `Closes #N` 由 CI 檢查。名詞以 `GLOSSARY.md` 為準，畫面規則見 `docs/agents/ui-changes.md`。

## Go rules package (`rules/`)

- **Pure**: the package code reads no clock (`time.Now`), network, files, database or environment. Today's date, rates and history arrive as arguments (ADR-0008), so the result depends only on the input. Tests reading `api-examples/` are fine: that I/O is the test's.
- **Identifiers use the current `GLOSSARY.md` terms**: 主類別 `Category`, 子類別 `Subcategory`, 店家 `Merchant`, 開帳日 `OpeningDate`, 分錄 `Posting`, 付款帳戶 `PaymentAccount`. The old TS names (`group` for 大類, `category` for 小類, 切換日) stay in the old code.
- **The commit shape follows its example**: a PR that changes the shape of `Ledger.Assemble` output updates `api-examples/commit-request.json` too.

## New Worker (`api/`)

- **No business rules**: the Worker does only Access verification, the ledger version check, format checks and SQL reads and writes (`SUM` and `GROUP BY` are fine: the Worker sums the monthly summary from postings in the commit batch, ADR-0010). Whether a value obeys a rule (transaction kinds, payment methods, postings sum to zero, fx cost) belongs to the Go rules package (ADR-0008). A check that needs `GLOSSARY.md` to explain it is a rule, not a format check.
- **Format checks reject, never drop**: a row with an unknown field or a `rows` key with an unknown table is a 400. Silently ignoring it would lose data the APP thinks it wrote. Foreign keys, `UNIQUE` and `NOT NULL` are left to D1; `writeCommit` turns a `SQLITE_CONSTRAINT` failure into a 400.
- **One commit is one `db.batch()`**: the ledger version guard is the first statement and the version bump the last, so a stale commit writes nothing. Never read a value before the batch and write based on it. One exception: the commit's transaction dates before the write, which pick the months to rebuild, are read in the same read as the ledger version; a version different from the commit's is a 409, so the batch's own guard proves nothing changed in between (ADR-0010).
- **No old Worker imports**: `api/` copies the modules it reuses (`access`, `env`, `errors`) and never imports from `worker/`.
- **Migrations are additive** (#146 decision 7): new tables and columns only. Avoid `CHECK` constraints that list values a rule may change (kinds, payment methods): SQLite cannot alter them without rebuilding the table.
- **Responses follow their examples**: a PR that changes a request or response shape updates its file in `api-examples/` too.

## APP screen state (`screen/`)

- **One type with an explicit state for data being sent**: data that goes through sending, failed and sent is one type with a state field, kept apart from the form (e.g. `Outgoing` in `screen/outbox.go`). The form edits a copy.

## D1 寫入（舊 Worker `worker/`）

- **先讀再寫要在同一個 batch 裡**：寫入要用到的值（金額、版本、分錄）如果在 `db.batch` 之前讀，讀完到寫入之間可能被別的請求改掉。改成在 batch 的語句裡用 SQL 讀（例如 `removeFromMonthlySummary` 用 `INSERT … SELECT` 讀分錄），或放一個會讓整個 batch 失敗的 guard（例如 `guardVersion`）。只有同一個請求內不會變的值可以先讀。
  - guard 要逐筆比對寫入用到的值：把每一筆的 id、金額、版本等串起來比（例如 `fx-cost.ts` 的 `FINGERPRINT`）。比筆數或加總擋不住：一筆刪除加上一筆同金額的新增，或只改匯率、估算標記的修改，加總都不變。
- **動到分錄的寫入一律經過 `ledger-write.ts`**：交易的新增、修改、刪除，現金盤點，期初餘額，都把這次的寫入（表頭，和 `postings.ts` 編好的分錄和角色）交給 `writeLedger`，不自己組 batch；稽核快照由 `writeLedger` 從 codec 解碼後的欄位產生。guard、月份彙總、稽核紀錄、換匯成本重算和它們的順序只寫在那裡；自己組 batch 漏掉一處，首頁的彙總就會和分錄對不上（例如 a48d554 補算時彙總算了兩次）。新的寫入路徑要過 `ledger-invariants.test.ts`。補算估算金額也經過 `ledger-write.ts`：`fillPendingEstimates` 只找出要補算的分錄、查匯率，彙總和分錄的語句、「還沒補算」的條件和順序由 `fillEstimate` 提供。
- **分錄加總為 0**：寫入前一定經過 `assertBalanced`。四捨五入時正負兩邊用同一個絕對值（見 `estimate`），不要各自進位。

## 交易的欄位

- **新欄位走完整條路**：由 `worker/test/transaction-fields.test.ts`（寫入、讀回、稽核快照、修改時沿用）和 `web/src/transaction-fields.test.ts`（離線預覽、編輯帶回）檢查。新欄位要加進兩邊的情境，給一個不是預設值的值；沒加時 `covered` 會型別錯誤。測試用的交易放在 `web/src/test-fixtures.ts`。
- **只有部分交易有值的欄位**（例如 `toAmount`、`homeAmount`）：在稽核快照裡沒有值時不放（`postings.ts` 的 `snapshotOf`），舊交易的稽核紀錄才不會多出欄位。

## 註解和文件

- **本機啟動條件跟著文件走**：改了 `pnpm dev` 需要的東西（新的 env 變數、`.dev.vars`、migration、port），同一個 PR 要更新 `docs/agents/browser-verification.md` 的啟動步驟。漏掉的話，照文件做瀏覽器檢查的 agent 會直接撞到錯誤（例如 #49 加了 Access 驗證，沒有 `.dev.vars` 時本機 `/api` 全部回 500）。
- **`#N` 指 GitHub 的 issue 或 PR 號碼**，不是 issue 標題前面的數字。標題前的「14：」是規格裡的工作順序，和號碼常常差 1～2 號（例如 #15 的標題是「14：外幣現金和兌換」）。寫 `#N` 前先用 `gh issue view N` 確認標題對得上。
- **不寫註解**：程式碼和設定檔都不得有註解。設定檔包含 YAML、shell 腳本、SQL migration、JSON、`.strings`、`web/index.html`、`.gitignore` 和 `.dev.vars.example`。完整的清單是 `scripts/comments.ts` 的 `SCANNERS`。產生的檔案（`pnpm-lock.yaml`）不檢查。識別字說明程式碼做什麼。不明顯的決定寫進 ADR（`docs/adr/`），限制寫成測試和測試名稱。`pnpm check` 的 `comments` 步驟（`scripts/comments.ts`）擋下新的註解。
  - 舊的註解用棘輪逐步刪掉：`scripts/comment-baseline.json` 記下每則現有註解的雜湊。新的或改寫過的註解不在裡面，檢查會失敗。baseline 只能變少。唯一的例外：`SCANNERS` 加進新的檔案種類時，同一個 PR 把那些檔案現有的註解加進 baseline，原有的項目不得改動。刪註解的流程是 `/delete-comment` skill。
  - 編譯器和工具讀的指令不算註解，清單是 `scripts/comments.ts` 的 `DIRECTIVES`。
