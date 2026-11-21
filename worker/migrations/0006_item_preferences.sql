CREATE TABLE item_preferences (
  category_id INTEGER NOT NULL REFERENCES accounts(id),
  item TEXT NOT NULL,
  hidden INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (category_id, item)
);
