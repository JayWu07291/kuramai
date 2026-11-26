# Coding standards

審查時讀這份。這裡只放要靠判斷、工具擋不下來的規則；型別、測試、PR body 的 `Closes #N` 由 CI 檢查。名詞以 `GLOSSARY.md` 為準，畫面規則見 `DESIGN.md`。

## Go rules package (`rules/`)

- **Pure**: the package code reads no clock (`time.Now`), network, files, database or environment. Today's date, rates and history arrive as arguments (ADR-0008), so the result depends only on the input. Tests reading `api-examples/` are fine: that I/O is the test's.
- **Identifiers use the current `GLOSSARY.md` terms**: 主類別 `Category`, 子類別 `Subcategory`, 店家 `Merchant`, 開帳日 `OpeningDate`, 分錄 `Posting`, 付款帳戶 `PaymentAccount`.
- **The commit shape follows its example**: a PR that changes the shape of `Ledger.Assemble` output updates `api-examples/commit-request.json` too.
- **Postings sum to zero**: when an amount is rounded, both sides of a transaction take the same absolute value (`TestEstimateRoundsBothSidesOfAHalfTheSameWay`). Round once and negate; rounding each side by itself breaks the sum at a half.

## Worker (`api/`)

- **No business rules**: the Worker does only Access verification, the ledger version check, format checks and SQL reads and writes (`SUM` and `GROUP BY` are fine: the Worker sums the monthly summary from postings in the commit batch, ADR-0010). Whether a value obeys a rule (transaction kinds, payment methods, postings sum to zero, fx cost) belongs to the Go rules package (ADR-0008). A check that needs `GLOSSARY.md` to explain it is a rule, not a format check.
- **Format checks reject, never drop**: a row with an unknown field or a `rows` key with an unknown table is a 400. Silently ignoring it would lose data the APP thinks it wrote. Foreign keys, `UNIQUE` and `NOT NULL` are left to D1; `writeCommit` turns a `SQLITE_CONSTRAINT` failure into a 400.
- **One commit is one `db.batch()`**: the ledger version guard is the first statement and the version bump the last, so a stale commit writes nothing. Never read a value before the batch and write based on it. One exception: the commit's transaction dates before the write, which pick the months to rebuild, are read in the same read as the ledger version; a version different from the commit's is a 409, so the batch's own guard proves nothing changed in between (ADR-0010).
- **Migrations are additive** (#146 decision 7): new tables and columns only. Avoid `CHECK` constraints that list values a rule may change (kinds, payment methods): SQLite cannot alter them without rebuilding the table.
- **Responses follow their examples**: a PR that changes a request or response shape updates its file in `api-examples/` too.

## APP screen state (`screen/`)

- **One type with an explicit state for data being sent**: data that goes through sending, failed and sent is one type with a state field, kept apart from the form (e.g. `Outgoing` in `screen/outbox.go`). The form edits a copy.

## 交易的欄位

- **新欄位走完整條路**：`rules.Entry` 加欄位時，`rules/input_test.go` 的 `TestEveryKindOfTransactionDecodesToTheEntrySent` 中有這個欄位的交易，要給它一個不是預設值的值。這個測試檢查送出的輸入解碼後和送出的相同（ADR-0013）。新欄位也要寫進稽核快照（`rules/entry.go` 的 `expenseSnapshot` 等）。
- **只有部分交易有值的欄位**（例如 `toAmount`、`homeAmount`）：在稽核快照裡沒有值時不放（`transferSnapshot`、`rules/stored.go` 的 `withHomeAmount`），其他交易的稽核紀錄才不會多出欄位。

## 註解和文件

- **本機啟動條件跟著文件走**：改了 `pnpm api:dev` 需要的東西（新的 env 變數、`api/.dev.vars`、migration、port），同一個 PR 要更新 `docs/agents/cloudflare-cli.md` 的「Local run」。漏掉的話，照文件啟動的 agent 會直接撞到錯誤（例如沒有 `ACCESS_DEV_BYPASS` 時，本機 `/api` 全部回 401 或 500）。
- **`#N` 指 GitHub 的 issue 或 PR 號碼**，不是 issue 標題前面的數字。標題前的「14：」是規格裡的工作順序，和號碼常常差 1～2 號（例如 #15 的標題是「14：外幣現金和兌換」）。寫 `#N` 前先用 `gh issue view N` 確認標題對得上。
- **不寫註解**：程式碼和設定檔都不得有註解。設定檔包含 YAML、shell 腳本、SQL migration、JSON、`.strings` 和 `.gitignore`。完整的清單是 `scripts/comments.ts` 的 `SCANNERS`。產生的檔案（`pnpm-lock.yaml`）不檢查。識別字說明程式碼做什麼。不明顯的決定寫進 ADR（`docs/adr/`），限制寫成測試和測試名稱。`pnpm check` 的 `comments` 步驟（`scripts/comments.ts`）擋下新的註解。
  - 舊的註解用棘輪逐步刪掉：`scripts/comment-baseline.json` 記下每則現有註解的雜湊。新的或改寫過的註解不在裡面，檢查會失敗。baseline 只能變少。唯一的例外：`SCANNERS` 加進新的檔案種類時，同一個 PR 把那些檔案現有的註解加進 baseline，原有的項目不得改動。刪註解的流程是 `/delete-comment` skill。
  - 編譯器和工具讀的指令不算註解，清單是 `scripts/comments.ts` 的 `DIRECTIVES`。
