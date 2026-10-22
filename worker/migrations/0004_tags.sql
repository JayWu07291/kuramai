-- 標籤：貼在交易上、可以貼好幾個的自訂標記（GLOSSARY「標籤」）。名稱不能重複。
CREATE TABLE tags (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL
);

CREATE TABLE transaction_tags (
  tx_id TEXT NOT NULL REFERENCES transactions(id),
  tag_id INTEGER NOT NULL REFERENCES tags(id),
  PRIMARY KEY (tx_id, tag_id)
);

CREATE INDEX transaction_tags_tag ON transaction_tags(tag_id);

-- 預設標籤：「非必要」排在記帳頁標籤面板的第一個。新增的標籤 sort_order 是 1，排在它後面。
INSERT INTO tags (name, sort_order, created_at) VALUES ('非必要', 0, strftime('%Y-%m-%dT%H:%M:%fZ', 'now'));
