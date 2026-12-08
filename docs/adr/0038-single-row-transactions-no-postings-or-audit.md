# 交易用單筆紀錄並移除 postings、input JSON 與 audit_log

個人記帳沒有單筆拆帳需求，也不透過 CLI 查回修改前的舊值。因此每筆交易改存為 `transactions` 的 1 列正規化紀錄，標籤另存獨立關聯表 `tx_tags`，移除 `postings`、`transactions.input` JSON、`transactions.version` 與 `audit_log`。本決定取代 ADR-0013 與 ADR-0023，並移除 ADR-0032 的稽核紀錄與單筆版本號。

## Considered Options

- **保留 `postings` 與 `input` JSON**：實測 30,000 筆交易下檔案從 8.15 MB 增至 13.41 MB，單帳戶與分類查詢慢 4 至 77 倍。
- **保留 `audit_log`**：30,000 筆新增即額外佔 7.27 至 26.46 MB，且使用者不會查詢舊值。

## Consequences

- **欄位與衍生結果**：`kind` 維持 5 種（`expense`、`income`、`transfer`、`cash_count`、`opening_balance`），外幣兌換與投資賣出皆為 `transfer`。寫入前由 `rules/` 算出 3 個 `int64`（1/1000，ADR-0030）衍生欄位：`account_delta`（`account_id` 幣別）、`to_account_delta`（`to_account_id` 幣別）與 `subcat_amount`（`subcategory_id` 的台幣金額），不另建重複的 `home_amount`。搭配覆蓋部分索引與 `UNIQUE(recurring_id, scheduled_date) WHERE recurring_id IS NOT NULL`（涵蓋軟刪除列，ADR-0034）。
- **延續自 ADR-0013、ADR-0023 與 ADR-0032 的領域不變式**：
  - 品項與付款方式存補過預設值的值；子類別改名不改變舊交易的品項。
  - 「待補算」只有 1 個意思：交易需要市場匯率且輸入沒有；列表只照 `pending_fill` 篩選。
  - 組裝與重放呼叫同一段編碼，並以性質測試（含盤點）驗證逐筆組裝與 SQL 餘額皆等於 `rules.Replay`（承接 ADR-0008 全量重算比對）。
  - 封存與開帳日檢查只在該次修改時執行；重放不檢查，避免舊交易因後來封存而失敗。
  - 同一天的盤點排在最後，帳上餘額算到盤點日結束；盤點實際金額另存 `actual_amount`，盤點差額為重放算出的結果，補記盤點日之前的交易會成為連帶交易。
  - 寫入時驗證標籤存在並去重，重放不檢查；標籤只可以改名，不得刪除。
  - 新增交易使用一般 `INSERT`，主鍵衝突即失敗，不得默默覆蓋既有交易。
  - 軟刪除保留 `deleted_at`；所有列表與彙總以 `deleted_at IS NULL` 過濾。目標交易已刪除時，修改操作失敗。
- **接受的代價**：轉出與轉入帳戶分放 2 欄，所有帳戶查詢必須集中於共用 SQL `VIEW` 或單一 Go 查詢模組，並以性質測試防漏查 `to_account_id`。帳本內不保留修改前舊值。日後新增交易欄位必須透過 `PRAGMA user_version` 執行 `ALTER TABLE` 遷移。
