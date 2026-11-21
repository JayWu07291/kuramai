INSERT INTO monthly_summary (month, account_id, amount)
SELECT substr(t.date, 1, 7), p.account_id, SUM(p.amount)
FROM transactions t
JOIN postings p ON p.tx_id = t.id
WHERE t.kind = 'opening_balance' AND t.deleted_at IS NULL
GROUP BY substr(t.date, 1, 7), p.account_id
ON CONFLICT (month, account_id) DO UPDATE SET amount = amount + excluded.amount;
