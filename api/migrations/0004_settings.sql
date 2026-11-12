-- 付款帳戶、主類別、子類別的其餘欄位，和標籤、品項偏好（#160）。
-- 這些列沒有自己的版本：送出時依 id upsert，後送出的覆蓋前面的（#149）。
-- 名稱不能重複、幣別和種類不能改、系統子類別不能封存都是規則，由 Go 規則套件決定，這裡不設 UNIQUE 或 CHECK（見 0001）。
-- 布林欄位存 0／1。封存只存有沒有封存，不存時間。

-- is_cash：現金帳戶只能用現金付款，其他付款帳戶是銀行帳戶（GLOSSARY「付款方式」）。
ALTER TABLE payment_accounts ADD COLUMN is_cash INTEGER NOT NULL DEFAULT 0;
ALTER TABLE payment_accounts ADD COLUMN icon TEXT;
ALTER TABLE payment_accounts ADD COLUMN sort_order INTEGER NOT NULL DEFAULT 0;
ALTER TABLE payment_accounts ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;

-- kind 是 expense 或 income，底下的子類別跟著它。預設值空字串只為了 ALTER TABLE：每一列都由 0005 或送出寫入 kind。
ALTER TABLE categories ADD COLUMN kind TEXT NOT NULL DEFAULT '';
ALTER TABLE categories ADD COLUMN icon TEXT;
ALTER TABLE categories ADD COLUMN color TEXT;
ALTER TABLE categories ADD COLUMN sort_order INTEGER NOT NULL DEFAULT 0;
ALTER TABLE categories ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;

-- is_system：系統子類別（匯兌損益、未記錄的現金支出），只由 0005 建立。
ALTER TABLE subcategories ADD COLUMN icon TEXT;
ALTER TABLE subcategories ADD COLUMN color TEXT;
ALTER TABLE subcategories ADD COLUMN sort_order INTEGER NOT NULL DEFAULT 0;
ALTER TABLE subcategories ADD COLUMN is_system INTEGER NOT NULL DEFAULT 0;
ALTER TABLE subcategories ADD COLUMN archived INTEGER NOT NULL DEFAULT 0;

-- 標籤：貼在交易上的自訂標記（GLOSSARY「標籤」）。交易和標籤的關聯由之後的 ticket 加入。
CREATE TABLE tags (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  sort_order INTEGER NOT NULL DEFAULT 0
);

-- 品項偏好：使用者對某個子類別底下某個品項的設定。hidden 的品項不出現在記帳頁的常用品項列。
-- 品項不是獨立的資料表，用（子類別, 品項）認出是哪一個品項。
CREATE TABLE item_preferences (
  subcategory_id TEXT NOT NULL REFERENCES subcategories(id),
  item TEXT NOT NULL,
  hidden INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (subcategory_id, item)
);
