CREATE TABLE monthly_summary (
  id INTEGER PRIMARY KEY,
  month TEXT NOT NULL,
  payment_account_id TEXT REFERENCES payment_accounts(id),
  subcategory_id TEXT REFERENCES subcategories(id),
  amount INTEGER NOT NULL
);

CREATE UNIQUE INDEX monthly_summary_cell
  ON monthly_summary(month, ifnull(payment_account_id, ''), ifnull(subcategory_id, ''));
