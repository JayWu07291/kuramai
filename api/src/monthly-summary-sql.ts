export function rebuildMonthsSql(months: string): [string, string] {
  return [
    `DELETE FROM monthly_summary WHERE month IN (SELECT value FROM json_each(${months}))`,
    `INSERT INTO monthly_summary (month, payment_account_id, subcategory_id, amount, orig_amount)
     SELECT m.value, p.payment_account_id, p.subcategory_id, SUM(p.amount),
       CASE WHEN a.currency <> 'TWD' THEN COALESCE(SUM(CASE WHEN p.orig_currency = a.currency THEN p.orig_amount END), 0) END
     FROM json_each(${months}) m
     JOIN transactions t ON t.date >= m.value || '-01' AND t.date < m.value || '-32'
     JOIN postings p ON p.tx_id = t.id
     LEFT JOIN payment_accounts a ON a.id = p.payment_account_id
     WHERE t.deleted_at IS NULL
     GROUP BY m.value, p.payment_account_id, p.subcategory_id`,
  ];
}
