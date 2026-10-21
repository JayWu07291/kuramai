-- 所有帳戶都在 accounts：付款帳戶（asset）、支出小類（expense）、收入小類（income）、equity。
-- 大類是 is_group = 1、parent_id 為空的 expense 列；小類掛在大類底下，最多兩層。
CREATE TABLE accounts (
  id INTEGER PRIMARY KEY,
  type TEXT NOT NULL CHECK (type IN ('asset', 'income', 'expense', 'equity')),
  parent_id INTEGER REFERENCES accounts(id),
  is_group INTEGER NOT NULL DEFAULT 0,
  is_system INTEGER NOT NULL DEFAULT 0,
  name TEXT NOT NULL,
  icon TEXT,
  color TEXT,
  sort_order INTEGER NOT NULL DEFAULT 0,
  institution TEXT,
  currency TEXT NOT NULL DEFAULT 'TWD',
  archived_at TEXT
);

CREATE INDEX accounts_parent ON accounts(parent_id);

-- id 由用戶端產生（UUID），作為冪等鍵。date 是交易日（YYYY-MM-DD）。
CREATE TABLE transactions (
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  date TEXT NOT NULL,
  item TEXT NOT NULL DEFAULT '',
  note TEXT,
  payment_method TEXT,
  status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'cleared', 'reconciled', 'void')),
  source TEXT NOT NULL CHECK (source IN ('mobile', 'web', 'statement')),
  version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  deleted_at TEXT
);

CREATE INDEX transactions_date ON transactions(date);

-- amount 是整數的台幣元。同一筆交易的分錄加總必須為 0，由 Worker 在寫入前檢查。
CREATE TABLE postings (
  id INTEGER PRIMARY KEY,
  tx_id TEXT NOT NULL REFERENCES transactions(id),
  account_id INTEGER NOT NULL REFERENCES accounts(id),
  amount INTEGER NOT NULL,
  orig_currency TEXT,
  orig_amount INTEGER,
  fx_rate REAL,
  is_estimate INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX postings_tx ON postings(tx_id);
CREATE INDEX postings_account ON postings(account_id);

-- 預設資料 --------------------------------------------------------------

INSERT INTO accounts (type, is_group, name, icon, color, sort_order) VALUES
  ('expense', 1, '飲食', 'utensils', '#f59e0b', 1),
  ('expense', 1, '消費', 'shopping-bag', '#ec4899', 2),
  ('expense', 1, '娛樂', 'gamepad-2', '#8b5cf6', 3),
  ('expense', 1, '交通', 'train-front', '#3b82f6', 4),
  ('expense', 1, '生活', 'house', '#14b8a6', 5),
  ('expense', 1, '學習', 'book-open', '#22c55e', 6),
  ('expense', 1, '健康', 'heart-pulse', '#ef4444', 7),
  ('expense', 1, '數位', 'smartphone', '#06b6d4', 8),
  ('expense', 1, '其他', 'ellipsis', '#9ca3af', 9);

-- 暫定的支出小類：匯入簡單記帳的 CSV 後會重新整理。
WITH c(grp, name, icon, sort_order) AS (VALUES
  ('飲食', '早餐', 'egg-fried', 1),
  ('飲食', '午餐', 'utensils', 2),
  ('飲食', '晚餐', 'soup', 3),
  ('飲食', '宵夜', 'moon', 4),
  ('飲食', '飲料', 'cup-soda', 5),
  ('飲食', '零食', 'cookie', 6),
  ('消費', '日用品', 'shopping-basket', 1),
  ('消費', '衣物', 'shirt', 2),
  ('消費', '3C', 'laptop', 3),
  ('娛樂', '周邊', 'sticker', 1),
  ('娛樂', 'CD/碟片', 'disc-3', 2),
  ('娛樂', '遊戲儲值', 'gamepad-2', 3),
  ('娛樂', '訂閱', 'repeat', 4),
  ('娛樂', '門票', 'ticket', 5),
  ('交通', '大眾運輸', 'bus', 1),
  ('交通', '火車', 'train-front', 2),
  ('交通', '計程車', 'car-taxi-front', 3),
  ('生活', '房租', 'house', 1),
  ('生活', '水電瓦斯', 'zap', 2),
  ('生活', '電話費', 'phone', 3),
  ('學習', '書籍', 'book-open', 1),
  ('學習', '課程', 'graduation-cap', 2),
  ('健康', '醫療', 'stethoscope', 1),
  ('健康', '藥品', 'pill', 2),
  ('數位', '軟體', 'app-window', 1),
  ('數位', '雲端服務', 'cloud', 2),
  ('其他', '雜項', 'ellipsis', 1)
)
INSERT INTO accounts (type, parent_id, name, icon, color, sort_order)
SELECT 'expense', g.id, c.name, c.icon, g.color, c.sort_order
FROM c JOIN accounts g ON g.is_group = 1 AND g.name = c.grp;

-- 系統小類：現金盤點的差額記在這裡，不能刪除。
INSERT INTO accounts (type, parent_id, is_system, name, icon, color, sort_order)
SELECT 'expense', id, 1, '未記錄的現金支出', 'wallet', color, 99
FROM accounts WHERE is_group = 1 AND name = '其他';

INSERT INTO accounts (type, name, icon, color, sort_order) VALUES
  ('income', '薪資', 'briefcase', '#22c55e', 1),
  ('income', '獎學金', 'award', '#eab308', 2),
  ('income', '家人給', 'users', '#f97316', 3),
  ('income', '股利', 'trending-up', '#06b6d4', 4),
  ('income', '其他', 'ellipsis', '#9ca3af', 5);

INSERT INTO accounts (type, name, icon, institution, sort_order) VALUES
  ('asset', '現金', 'wallet', NULL, 1),
  ('asset', '郵局', 'landmark', '中華郵政', 2),
  ('asset', '玉山綜存', 'landmark', '玉山銀行', 3),
  ('asset', '玉山交割', 'landmark', '玉山銀行', 4);

INSERT INTO accounts (type, name, sort_order) VALUES
  ('equity', '期初餘額', 1);
