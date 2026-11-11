-- 稽核紀錄：交易的每個欄位怎麼變的。新增、修改、刪除都寫入，一個欄位一列。Worker 只新增，不修改也不刪除。
-- 變更列由 Go 規則套件產生（ADR-0008）。old_value、new_value 是 JSON 字串。
-- 沒有舊值時 old_value 是 NULL：新增的每個欄位，和刪除的 deletedAt。兩者用 reason 區分。
-- reason 是原因（新增、修改、刪除等），actor 是操作的裝置。
CREATE TABLE audit_log (
  id INTEGER PRIMARY KEY,
  tx_id TEXT NOT NULL REFERENCES transactions(id),
  field TEXT NOT NULL,
  old_value TEXT,
  new_value TEXT,
  reason TEXT NOT NULL,
  actor TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE INDEX audit_log_tx ON audit_log(tx_id);
