import { ledgerVersionQuery } from "./commit";
import { validationError } from "./errors";

/** `YYYY-MM`，月份是 01～12。 */
export function parseMonth(month: string | undefined): string {
  if (!month || !/^\d{4}-(0[1-9]|1[0-2])$/.test(month)) throw validationError("month 要是 YYYY-MM");
  return month;
}

type TransactionRecord = {
  id: string;
  kind: string;
  date: string;
  item: string;
  note: string | null;
  payment_method: string | null;
  version: number;
  created_at: string;
  updated_at: string;
};

type PostingRecord = {
  tx_id: string;
  payment_account_id: string | null;
  subcategory_id: string | null;
  amount: number;
  orig_currency: string | null;
  orig_amount: number | null;
  fx_rate: number | null;
  is_estimate: number;
};

const IN_MONTH = "t.deleted_at IS NULL AND t.date >= ?1 || '-01' AND t.date < ?1 || '-32'";

/**
 * 一個月份的交易列表（不含軟刪除的交易），每筆帶它的分錄，格式見 `api-examples/transactions-200.json`。
 * 帳本版本號和列表在同一個 batch 讀：batch 是同一個交易，讀到的版本號一定對應這份列表。
 */
export async function listTransactionsOfMonth(db: D1Database, month: string) {
  const [ledger, txs, postings] = await db.batch<Record<string, unknown>>([
    ledgerVersionQuery(db),
    db
      .prepare(
        `SELECT t.id, t.kind, t.date, t.item, t.note, t.payment_method, t.version, t.created_at, t.updated_at
         FROM transactions t WHERE ${IN_MONTH}
         ORDER BY t.date DESC, t.created_at DESC, t.id`,
      )
      .bind(month),
    db
      .prepare(
        `SELECT p.tx_id, p.payment_account_id, p.subcategory_id, p.amount, p.orig_currency, p.orig_amount, p.fx_rate, p.is_estimate
         FROM postings p JOIN transactions t ON t.id = p.tx_id
         WHERE ${IN_MONTH}
         ORDER BY p.id`,
      )
      .bind(month),
  ]);
  // 分錄放進所屬的交易，不再帶 tx_id。D1 沒有布林，is_estimate 存成 0／1。
  const byTx = new Map<string, (Omit<PostingRecord, "tx_id" | "is_estimate"> & { is_estimate: boolean })[]>();
  for (const { tx_id, is_estimate, ...p } of postings.results as PostingRecord[]) {
    const list = byTx.get(tx_id) ?? [];
    list.push({ ...p, is_estimate: is_estimate === 1 });
    byTx.set(tx_id, list);
  }
  return {
    ledgerVersion: (ledger.results[0] as { version: number }).version,
    transactions: (txs.results as TransactionRecord[]).map((t) => ({ ...t, postings: byTx.get(t.id) ?? [] })),
  };
}
