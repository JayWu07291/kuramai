# 定期交易於本機端觸發產生並以部分唯一索引防重複

定期交易不依賴雲端排程，由 iPhone 打開或回到前景，以及 Windows CLI 執行 `sync` 或獨立 `recurring generate` 時，補上「排定日 ≤ 台灣今天」的交易。已配對裝置必須在連網拉取後產生，未配對單機裝置直接於本機產生。系統同時用應用層檢查與 SQLite 部分唯一索引 `UNIQUE(recurring_id, scheduled_date) WHERE recurring_id IS NOT NULL` 防止重複。

## Considered Options

- **使用雲端 Cron 定期產生交易**：此舉引入第二個寫入者，破壞單一 Go 規則與單寫入者快照架構（ADR-0001、ADR-0003）。
- **只由 iPhone 開啟 App 時產生，Windows CLI 跳過**：Windows GUI 透過 CLI 查帳、對帳與同步時會缺少到期定期交易，必須另開手機才能補出。
- **只靠應用層檢查、不在資料庫加唯一索引（舊 D1 做法）**：此做法失去資料庫層最終防線。改採本機 SQLite 後直接建立部分唯一索引。

## Consequences

- 部分唯一索引涵蓋已軟刪除的交易列。刪除某排定日產生的交易即代表跳過該日，重開 App 或再次執行 `sync`／`recurring generate` 不會再次補出。
- iPhone 與 CLI 共用同一套 `ledger.Store.GenerateDueRecurring` 邏輯；外幣定期交易離線無法取得市場匯率時先標為待補算，待連網同步後補算。
