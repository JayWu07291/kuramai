CREATE TABLE ledger (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  version INTEGER NOT NULL
);

INSERT INTO ledger (id, version) VALUES (1, 0);

CREATE TABLE payment_accounts (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  currency TEXT NOT NULL
);

CREATE TABLE categories (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL
);

CREATE TABLE subcategories (
  id TEXT PRIMARY KEY,
  category_id TEXT NOT NULL REFERENCES categories(id),
  name TEXT NOT NULL
);

CREATE TABLE transactions (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  date TEXT NOT NULL,
  item TEXT NOT NULL,
  note TEXT,
  payment_method TEXT,
  version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  deleted_at TEXT
);

CREATE INDEX transactions_date ON transactions(date);

CREATE TABLE postings (
  id INTEGER PRIMARY KEY,
  tx_id TEXT NOT NULL REFERENCES transactions(id),
  payment_account_id TEXT REFERENCES payment_accounts(id),
  subcategory_id TEXT REFERENCES subcategories(id),
  amount INTEGER NOT NULL,
  orig_currency TEXT,
  orig_amount INTEGER,
  fx_rate REAL,
  is_estimate INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX postings_tx ON postings(tx_id);
