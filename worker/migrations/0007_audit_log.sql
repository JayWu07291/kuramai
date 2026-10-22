-- 稽核紀錄：交易的每個欄位怎麼變的。新增、修改、刪除都寫入，一個欄位一列。
-- old_value、new_value 是 JSON（新增時 old_value 是 NULL），actor 是操作者的裝置（mobile / web）。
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
