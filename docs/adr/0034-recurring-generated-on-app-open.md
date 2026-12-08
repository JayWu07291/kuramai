# 定期交易由 iPhone 打開時補上，不用 Cron，SQLite 加部分 UNIQUE 索引

iPhone 打開或回到前景、有連線、完成 R2 拉取同步後，補上全部「排定日 ≤ 今天」、還沒產生的交易。今天是台灣時間（固定 UTC+8）的日期（ADR-0037）。離線時不產生。不用雲端 Cron 產生，維持單一 Go 規則與 Local-First 架構（#350、ADR-0037、ADR-0039）。

防止重複的唯一鍵是「定期交易 + 排定日」。本機 SQLite 加上部分唯一索引 `UNIQUE(recurring_id, scheduled_date) WHERE recurring_id IS NOT NULL`（涵蓋軟刪除列，ADR-0038），同時由規則套件在產生前檢查，雙重防止重複產生。

## Considered Options

- **雲端排程產生**：交易準時出現，但必須額外維護雲端執行環境與第二套寫入路徑，違反單一寫入者架構（ADR-0039）。
- **只靠應用層檢查、不加 SQLite UNIQUE 索引**：失去資料庫層的防重複保險。

## Consequences

- 接受的代價：很久沒打開 iPhone 時，交易會晚出現。交易日是排定日，所以月支出不會錯。
- 現在只有 iPhone 產生，CLI 不產生。Windows APP 之後用同一套核心邏輯產生。
- 產生的交易記住來源的定期交易（`recurring_id`）和排定日（`scheduled_date`）。刪除產生的交易是軟刪除，唯一鍵還在，所以不會重新產生。
- 定期交易存於本機 SQLite 並隨 R2 加密快照同步（ADR-0037、ADR-0039）。
- 改週期不會重複產生：唯一鍵用排定日，不依賴週期的格式。修改週期後，只產生最後 1 筆已產生的排定日之後的日期。
- 不做通知，不做手動產生的按鈕。產生失敗時，下次打開 APP 會再試。
