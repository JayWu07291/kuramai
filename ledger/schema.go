package ledger

const (
	CurrentUserVersion = 1
	userVersion        = CurrentUserVersion
)

var schemaV1 = []string{
	`CREATE TABLE ledger_meta (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  ledger_version INTEGER NOT NULL DEFAULT 0
)`,
	`INSERT INTO ledger_meta (id, ledger_version) VALUES (1, 0)`,
	`CREATE TABLE ledger_cas_guard (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  expected_version INTEGER NOT NULL
)`,
	`CREATE TRIGGER trg_ledger_cas
BEFORE INSERT ON ledger_cas_guard
BEGIN
  SELECT CASE
    WHEN (SELECT ledger_version FROM ledger_meta WHERE id = 1) IS NOT NEW.expected_version
    THEN RAISE(ABORT, 'LEDGER_VERSION_MISMATCH')
  END;
  UPDATE ledger_meta SET ledger_version = ledger_version + 1 WHERE id = 1;
END`,
	`CREATE TRIGGER trg_ledger_cas_cleanup
AFTER INSERT ON ledger_cas_guard
BEGIN
  DELETE FROM ledger_cas_guard;
END`,
	`CREATE TABLE payment_accounts (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  kind TEXT NOT NULL CHECK (kind IN ('cash','bank','ic_card','investment')),
  currency TEXT NOT NULL,
  settlement_account_id TEXT REFERENCES payment_accounts(id),
  icon TEXT,
  sort_order INTEGER NOT NULL DEFAULT 0,
  archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0,1))
)`,
	`CREATE TABLE categories (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL CHECK (kind IN ('expense','income')),
  name TEXT NOT NULL,
  icon TEXT,
  sort_order INTEGER NOT NULL DEFAULT 0,
  archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0,1)),
  UNIQUE(kind, name),
  UNIQUE(id, kind)
)`,
	`CREATE TABLE subcategories (
  id TEXT PRIMARY KEY,
  category_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('expense','income')),
  name TEXT NOT NULL,
  icon TEXT,
  swatch INTEGER NOT NULL CHECK (swatch BETWEEN 1 AND 10),
  sort_order INTEGER NOT NULL DEFAULT 0,
  is_system INTEGER NOT NULL DEFAULT 0 CHECK (is_system IN (0,1)),
  archived INTEGER NOT NULL DEFAULT 0 CHECK (archived IN (0,1)),
  UNIQUE(kind, name),
  FOREIGN KEY (category_id, kind) REFERENCES categories(id, kind)
)`,
	`CREATE TABLE tags (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE
)`,
	`CREATE TABLE merchants (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  last_subcategory_id TEXT REFERENCES subcategories(id),
  last_payment_account_id TEXT REFERENCES payment_accounts(id),
  last_item TEXT
)`,
	`CREATE TABLE recurring_rules (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL CHECK (kind IN ('expense','income','transfer')),
  subcategory_id TEXT REFERENCES subcategories(id),
  account_id TEXT NOT NULL REFERENCES payment_accounts(id),
  to_account_id TEXT REFERENCES payment_accounts(id),
  payment_method TEXT CHECK (payment_method IS NULL OR payment_method IN ('cash','card','remit','epay','tap')),
  merchant_id TEXT REFERENCES merchants(id),
  item TEXT NOT NULL,
  amount INTEGER NOT NULL,
  currency TEXT NOT NULL,
  tag_ids_json TEXT NOT NULL DEFAULT '[]',
  note TEXT,
  freq TEXT NOT NULL CHECK (freq IN ('weekly','monthly','yearly')),
  interval_n INTEGER NOT NULL CHECK (interval_n >= 1),
  weekdays_json TEXT NOT NULL DEFAULT '[]',
  month_days_json TEXT NOT NULL DEFAULT '[]',
  year_month INTEGER CHECK (year_month IS NULL OR year_month BETWEEN 1 AND 12),
  year_day INTEGER CHECK (year_day IS NULL OR year_day BETWEEN 1 AND 31),
  start_date TEXT NOT NULL,
  end_kind TEXT NOT NULL CHECK (end_kind IN ('never','until','count')),
  end_date TEXT,
  end_count INTEGER CHECK (end_count IS NULL OR end_count >= 1),
  stopped INTEGER NOT NULL DEFAULT 0 CHECK (stopped IN (0,1)),
  resumed_from TEXT,
  last_generated TEXT,
  generated_count INTEGER NOT NULL DEFAULT 0 CHECK (generated_count >= 0)
)`,
	`CREATE TABLE budgets (
  category_id TEXT PRIMARY KEY,
  amount INTEGER NOT NULL CHECK (amount >= 0)
)`,
	`CREATE TABLE transactions (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL CHECK (kind IN ('expense','income','transfer','cash_count','opening_balance')),
  date TEXT NOT NULL,
  item TEXT NOT NULL,
  subcategory_id TEXT REFERENCES subcategories(id),
  account_id TEXT NOT NULL REFERENCES payment_accounts(id),
  to_account_id TEXT REFERENCES payment_accounts(id),
  merchant_id TEXT REFERENCES merchants(id),
  note TEXT,
  payment_method TEXT CHECK (payment_method IS NULL OR payment_method IN ('cash','card','remit','epay','tap')),
  orig_currency TEXT NOT NULL,
  orig_amount INTEGER NOT NULL,
  to_orig_currency TEXT,
  to_orig_amount INTEGER,
  account_delta INTEGER NOT NULL,
  to_account_delta INTEGER,
  subcat_amount INTEGER NOT NULL,
  market_rate REAL,
  is_estimate INTEGER NOT NULL DEFAULT 0 CHECK (is_estimate IN (0,1)),
  pending_fill INTEGER NOT NULL DEFAULT 0 CHECK (pending_fill IN (0,1)),
  actual_amount INTEGER,
  recurring_id TEXT REFERENCES recurring_rules(id),
  scheduled_date TEXT,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  deleted_at TEXT,
  CHECK ((to_account_id IS NULL) = (to_account_delta IS NULL)),
  CHECK ((recurring_id IS NULL) = (scheduled_date IS NULL))
)`,
	`CREATE TABLE tx_tags (
  tx_id TEXT NOT NULL REFERENCES transactions(id),
  tag_id TEXT NOT NULL REFERENCES tags(id),
  PRIMARY KEY (tx_id, tag_id)
)`,
	`CREATE UNIQUE INDEX idx_tx_recurring_unique
  ON transactions(recurring_id, scheduled_date)
  WHERE recurring_id IS NOT NULL`,
	`CREATE INDEX idx_tx_live_date ON transactions(date, created_at, id) WHERE deleted_at IS NULL`,
	`CREATE INDEX idx_tx_live_subcat_date ON transactions(subcategory_id, date, subcat_amount) WHERE deleted_at IS NULL AND subcategory_id IS NOT NULL`,
	`CREATE INDEX idx_tx_live_account ON transactions(account_id, date, account_delta) WHERE deleted_at IS NULL`,
	`CREATE INDEX idx_tx_live_to_account ON transactions(to_account_id, date, to_account_delta) WHERE deleted_at IS NULL AND to_account_id IS NOT NULL`,
	`CREATE INDEX idx_tx_live_pending ON transactions(date, id) WHERE deleted_at IS NULL AND pending_fill = 1`,
	`CREATE INDEX idx_tx_live_merchant ON transactions(merchant_id, date) WHERE deleted_at IS NULL AND merchant_id IS NOT NULL`,
	`CREATE VIEW v_account_ledger AS
SELECT
  id AS tx_id, kind, date, created_at, item, subcategory_id, merchant_id, note,
  account_id AS payment_account_id, to_account_id AS peer_account_id,
  'out' AS side, account_delta AS delta, orig_currency, orig_amount,
  market_rate, is_estimate, pending_fill, actual_amount, recurring_id
FROM transactions
WHERE deleted_at IS NULL
UNION ALL
SELECT
  id AS tx_id, kind, date, created_at, item, subcategory_id, merchant_id, note,
  to_account_id AS payment_account_id, account_id AS peer_account_id,
  'in' AS side, to_account_delta AS delta,
  COALESCE(to_orig_currency, orig_currency) AS orig_currency,
  COALESCE(to_orig_amount, orig_amount) AS orig_amount,
  market_rate, is_estimate, pending_fill, actual_amount, recurring_id
FROM transactions
WHERE deleted_at IS NULL AND to_account_id IS NOT NULL`,
	`PRAGMA user_version = 1`,
}
