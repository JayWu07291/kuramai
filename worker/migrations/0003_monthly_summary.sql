-- 月份 × 帳戶的彙總：amount 是該月（依交易日）這個帳戶所有分錄的加總。
-- 寫入交易時在同一個 D1 batch 裡一起更新，首頁的月支出、月收入只讀這張表。
CREATE TABLE monthly_summary (
  month TEXT NOT NULL,
  account_id INTEGER NOT NULL REFERENCES accounts(id),
  amount INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (month, account_id)
);

-- 補上這張表建立前就記下的交易。
INSERT INTO monthly_summary (month, account_id, amount)
SELECT substr(t.date, 1, 7), p.account_id, SUM(p.amount)
FROM transactions t
JOIN postings p ON p.tx_id = t.id
WHERE t.deleted_at IS NULL
GROUP BY substr(t.date, 1, 7), p.account_id;
