import { validationError } from "./errors";
import { readWithVersion } from "./settings";

export function parseSince(since: string | undefined) {
  if (!since || !/^\d{4}-\d{2}-\d{2}$/.test(since)) throw validationError("since 要是 YYYY-MM-DD");
  return since;
}

export function parseItemUsageQuery(subcategory: string | undefined, since: string | undefined) {
  if (!subcategory) throw validationError("subcategory 要是子類別的 id");
  return { subcategory, since: parseSince(since) };
}

type ItemRow = {
  item: string;
  last_date: string | null;
  count: number;
  last_created_at: string | null;
  last_amount: number | null;
  last_currency: string | null;
  last_payment_account_id: string | null;
  last_payment_method: string | null;
  hidden: number;
};

const ITEMS = `
WITH used AS (
  SELECT t.item, t.date, t.created_at, t.input,
    ROW_NUMBER() OVER (PARTITION BY t.item ORDER BY t.created_at DESC, t.id DESC) AS recency,
    MAX(t.date) OVER (PARTITION BY t.item) AS last_date,
    SUM(t.date >= ?2) OVER (PARTITION BY t.item) AS count
  FROM transactions t
  WHERE t.deleted_at IS NULL AND t.item <> '' AND json_extract(t.input, '$.subcategoryId') = ?1
)
SELECT u.item, u.last_date, u.count, u.created_at AS last_created_at,
  json_extract(u.input, '$.amount') AS last_amount,
  json_extract(u.input, '$.currency') AS last_currency,
  json_extract(u.input, '$.paymentAccountId') AS last_payment_account_id,
  json_extract(u.input, '$.paymentMethod') AS last_payment_method,
  COALESCE(p.hidden, 0) AS hidden
FROM used u LEFT JOIN item_preferences p ON p.subcategory_id = ?1 AND p.item = u.item
WHERE u.recency = 1
UNION ALL
SELECT p.item, NULL, 0, NULL, NULL, NULL, NULL, NULL, p.hidden
FROM item_preferences p
WHERE p.subcategory_id = ?1 AND p.item NOT IN (SELECT item FROM used)`;

const LAST_PAYMENT = `
SELECT json_extract(t.input, '$.paymentAccountId') AS payment_account_id, json_extract(t.input, '$.paymentMethod') AS payment_method
FROM transactions t
WHERE t.deleted_at IS NULL AND t.kind = ?1
ORDER BY t.created_at DESC, t.id DESC
LIMIT 1`;

type PaymentRow = { payment_account_id: string; payment_method: string | null };

export async function readItemUsage(db: D1Database, subcategory: string, since: string) {
  const { ledgerVersion, results } = await readWithVersion(db, [
    db.prepare(ITEMS).bind(subcategory, since),
    db.prepare(LAST_PAYMENT).bind("expense"),
    db.prepare(LAST_PAYMENT).bind("income"),
  ]);
  const [items, expense, income] = results;
  const [lastExpense] = expense.results as PaymentRow[];
  const [lastIncome] = income.results as PaymentRow[];
  return {
    ledgerVersion,
    items: (items.results as ItemRow[]).map((r) => ({
      ...r,
      hidden: r.hidden === 1,
    })),
    last_payment: {
      expense: lastExpense ?? null,
      income: lastIncome ? { payment_account_id: lastIncome.payment_account_id } : null,
    },
  };
}
