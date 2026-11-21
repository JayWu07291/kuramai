CREATE TABLE monthly_summary (
  month TEXT NOT NULL,
  account_id INTEGER NOT NULL REFERENCES accounts(id),
  amount INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (month, account_id)
);

INSERT INTO monthly_summary (month, account_id, amount)
SELECT substr(t.date, 1, 7), p.account_id, SUM(p.amount)
FROM transactions t
JOIN postings p ON p.tx_id = t.id
WHERE t.deleted_at IS NULL
GROUP BY substr(t.date, 1, 7), p.account_id;
