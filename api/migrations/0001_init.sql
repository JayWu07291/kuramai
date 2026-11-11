-- 新 Worker 的第一個 migration。
-- migration 只能新增資料表或欄位（#146 決定 7），所以這裡不放會隨規則改變的 CHECK（例如交易種類、付款方式的清單）：
-- CHECK 改不了，只能重建資料表。交易種類和付款方式由 Go 規則套件決定，Worker 只檢查格式。

-- 帳本版本號：整本帳本 1 個整數，每次成功送出加 1。APP 送出時帶讀到的版本號，不一致就擋下（ADR-0008）。
CREATE TABLE ledger (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  version INTEGER NOT NULL
);

INSERT INTO ledger (id, version) VALUES (1, 0);

-- 付款帳戶、主類別、子類別：只放交易需要的最小欄位，其餘欄位由 #160 新增。
-- id 是 APP 決定的字串。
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

-- 交易。id 由 APP 產生（UUID）。date 是交易日（YYYY-MM-DD）。
-- version：新增時是 1，只有成為目標交易時加 1。deleted_at 有值表示軟刪除。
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

-- 分錄：Go 規則套件算出的結果，依 tx_id 整組取代。amount 是整數台幣元。
-- 分錄記在付款帳戶或子類別上，由 Go 決定；Worker 不檢查加總為 0（那是規則，不是格式）。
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
