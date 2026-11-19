// 月彙總的重算語句（ADR-0010）。這個檔案不 import 別的檔案：重設指令（scripts/reset-db.ts）直接用 Node 載入它。

/**
 * 重算月份的 2 個語句：先刪除這些月份的全部格，再用 1 個 INSERT … SELECT … GROUP BY 從分錄寫入。
 * months 是 SQL 運算式，值是月份（YYYY-MM）的 JSON 陣列，月份不能重複：送出時是綁定的參數 ?1，重設時是全部交易的月份。
 *
 * - 一格是月份 × 付款帳戶或子類別，amount 是該月（依交易日）沒有刪除的交易記在這格的分錄的總和。沒有分錄的格沒有列。
 * - orig_amount 只有外幣帳戶的格有值：該格分錄中，幣別和帳戶幣別相同的原幣金額總和。台幣帳戶和子類別的格是 NULL。
 * - 交易日用範圍比對，用得到 transactions_date 索引；分錄用 postings_tx 索引依交易讀。
 */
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

/** 重設時重建全部月份：months 是全部交易（含刪除的）的交易日所在的月份。 */
export const ALL_MONTHS = "(SELECT json_group_array(DISTINCT substr(date, 1, 7)) FROM transactions)";
