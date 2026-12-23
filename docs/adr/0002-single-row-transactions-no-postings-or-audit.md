# 交易採單筆正規化列，不設分錄與稽核表

每筆交易在正規化的 `transactions` 表中佔 1 列，標籤存於 `tx_tags` 關聯表。本架構移除舊版分錄表與稽核紀錄結構。交易維持 5 種 `kind`，寫入前 `rules/` 算出 3 個 `int64` 衍生欄位。

## Considered Options

- **保留 `postings` 與 `input` JSON（舊架構）**：30,000 筆（含 5% 軟刪除）下，舊檔達 13.41 MB，比單筆列（8.15 MB）大 64%。實測查詢效能明顯落後：
  - 單帳戶餘額慢 77 倍（14.075 vs 0.183 ms）
  - 最新 50 筆慢 41 倍（16.454 vs 0.405 ms）
  - 常用品項慢 8 倍（38.534 vs 4.705 ms）
- **保留 `audit_log` 稽核紀錄**：30,000 筆新增（不含修改）下，逐欄位稽核（300,000 列）佔 26.46 MB，單列 JSON 稽核亦佔 7.27 MB。現行改用 R2 歷史序號快照提供時間回溯（ADR-0003）。
- **將 `kind` 拆成 7 種（另設 `exchange` 與 `sell`）**：此做法違背 `GLOSSARY.md` 對轉帳的定義，並會誤觸欄位不得修改的限制。

## Consequences

- 本架構移除以下 4 項舊儲存結構：
  - `postings` 分錄表
  - `transactions.input` JSON 欄位
  - `transactions.version` 欄位
  - `audit_log` 稽核表
- 交易 `kind` 固定為以下 5 種：
  - 支出
  - 收入
  - 轉帳
  - 期初餘額
  - 盤點
- 寫入前算出的 3 個 `int64` 衍生欄位固定為：
  - `account_delta`
  - `to_account_delta`
  - `subcat_amount`
- 寫入組裝與全量重放共用同一段規則編碼，並以性質測試驗證每步寫入與重放完全一致。重放時略過以下 3 項寫入前檢查：
  - 封存狀態
  - 開帳日限制
  - 標籤存在性
- 新增交易用一般 `INSERT` 防止覆蓋既有列。修改已軟刪除的目標交易必須失敗。
- 盤點另存 `actual_amount` 且同日排在最後，重算時會更新差額。
- `pending_fill` 為待補算的唯一欄位定義，消除 Go 與 SQL 兩份條件。
- `tx_tags` 直接參照標籤 ID 且重放略過存在檢查，因此標籤只可以改名，不得刪除。
- 正規化針對 `transactions` 與 `tx_tags`。`recurring_rules` 屬規則定義表，仍保留其 JSON 欄位。
