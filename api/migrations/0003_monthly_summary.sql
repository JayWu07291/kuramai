-- 月彙總：月份 × 付款帳戶或子類別的一格，amount 是該月（依交易日）這格沒有刪除的交易的全部分錄的總和。
-- 新值由 Go 規則套件算出，送出時 Worker 直接覆寫，不加減（ADR-0008）。畫面依月份讀它，不掃描分錄（ADR-0001）。
-- payment_account_id 和 subcategory_id 剛好一個有值，和分錄相同。這是規則，由 Go 決定，Worker 和 D1 都不檢查（見 0001）。
CREATE TABLE monthly_summary (
  id INTEGER PRIMARY KEY,
  month TEXT NOT NULL,
  payment_account_id TEXT REFERENCES payment_accounts(id),
  subcategory_id TEXT REFERENCES subcategories(id),
  amount INTEGER NOT NULL
);

-- 一格只有一列。NULL 在 UNIQUE 中互不相等，所以用 ifnull 把 NULL 當成空字串比較。
-- 這個索引以 month 開頭，依月份讀取也用它。
CREATE UNIQUE INDEX monthly_summary_cell
  ON monthly_summary(month, ifnull(payment_account_id, ''), ifnull(subcategory_id, ''));
