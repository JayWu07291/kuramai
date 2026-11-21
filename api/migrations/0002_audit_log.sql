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
