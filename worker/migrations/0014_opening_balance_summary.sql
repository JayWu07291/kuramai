-- 期初餘額也計入月份彙總（#85）：monthly_summary 是「這個帳戶所有分錄的加總」（0003），期初餘額原本是唯一的例外。
-- 首頁只讀支出和收入小類，期初餘額記在付款帳戶和 equity 上，月支出和月收入不變。補上已經記下的期初餘額。
INSERT INTO monthly_summary (month, account_id, amount)
SELECT substr(t.date, 1, 7), p.account_id, SUM(p.amount)
FROM transactions t
JOIN postings p ON p.tx_id = t.id
WHERE t.kind = 'opening_balance' AND t.deleted_at IS NULL
GROUP BY substr(t.date, 1, 7), p.account_id
ON CONFLICT (month, account_id) DO UPDATE SET amount = amount + excluded.amount;
