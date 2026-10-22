-- 品項偏好：使用者對某個小類底下某個品項的設定。目前只有「隱藏」：隱藏的品項不出現在記帳頁的常用品項列。
-- 品項不是獨立的資料表，用（小類, 品項名稱）認出是哪一個品項。
CREATE TABLE item_preferences (
  category_id INTEGER NOT NULL REFERENCES accounts(id),
  item TEXT NOT NULL,
  hidden INTEGER NOT NULL DEFAULT 0,
  updated_at TEXT NOT NULL,
  PRIMARY KEY (category_id, item)
);
