-- 月彙總改由 Worker 在送出的 batch 從分錄加總（ADR-0010，#205），帳戶餘額改讀月彙總。
-- orig_amount：只有外幣帳戶的格有值，是該格分錄中幣別和帳戶幣別相同的原幣金額總和（百分之一單位）。其他格是 NULL。
ALTER TABLE monthly_summary ADD COLUMN orig_amount INTEGER;

-- 帳戶餘額依付款帳戶加總全部月份的格，不掃描整張月彙總。
CREATE INDEX monthly_summary_account ON monthly_summary(payment_account_id);

-- 依新的規則重建全部月份：舊的格由 APP 送來，沒有 orig_amount。語句和 api/src/monthly-summary-sql.ts 的 rebuildMonthsSql 相同，
-- 月份是全部交易的交易日所在的月份。migration 不會再改，之後改語句時這裡不跟著改。
DELETE FROM monthly_summary;
INSERT INTO monthly_summary (month, payment_account_id, subcategory_id, amount, orig_amount)
SELECT m.value, p.payment_account_id, p.subcategory_id, SUM(p.amount),
  CASE WHEN a.currency <> 'TWD' THEN COALESCE(SUM(CASE WHEN p.orig_currency = a.currency THEN p.orig_amount END), 0) END
FROM json_each((SELECT json_group_array(DISTINCT substr(date, 1, 7)) FROM transactions)) m
JOIN transactions t ON t.date >= m.value || '-01' AND t.date < m.value || '-32'
JOIN postings p ON p.tx_id = t.id
LEFT JOIN payment_accounts a ON a.id = p.payment_account_id
WHERE t.deleted_at IS NULL
GROUP BY m.value, p.payment_account_id, p.subcategory_id;
