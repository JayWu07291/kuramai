import type { Currency } from "./currency";
import { fxCostBusy, planRevaluation } from "./fx-cost";
import { getTransaction, notFound, VersionConflict } from "./transaction-read";

/**
 * 修改和刪除的 batch 的第一個語句：version 不符或已刪除時讓整個 batch 失敗並回滾，
 * 擋住讀完版本到寫入之間被別的請求改掉的情況。SQLite 只能在 trigger 裡 RAISE，
 * 所以用 json() 解析 UUID 失敗來中止；參數取自那一列，SQLite 不會提前算。
 */
export function guardVersion(db: D1Database, id: string, version: number): D1PreparedStatement {
  return db
    .prepare(
      `SELECT CASE WHEN version = ?2 AND deleted_at IS NULL THEN 1 ELSE json(id) END
       FROM transactions WHERE id = ?1`,
    )
    .bind(id, version);
}

/** guardVersion 或換匯成本重算的 guard（planRevaluation）讓 batch 失敗。 */
export const isGuardFailure = (err: unknown) => err instanceof Error && err.message.includes("malformed JSON");

/** 換匯成本重算的 guard 失敗（同一個外幣帳戶剛被別的請求改過）時，重讀再寫的次數上限。 */
export const FX_RETRIES = 3;

/**
 * guard 讓 batch 失敗後決定怎麼辦：交易已刪除或版本不符時回報 404 或 409；版本沒變表示是換匯成本重算的
 * guard 擋下的，次數還沒用完就回傳 null，讓呼叫的地方重讀再寫。
 */
export async function afterGuardFailure(
  db: D1Database,
  id: string,
  version: number,
  err: unknown,
  attempt: number,
): Promise<unknown> {
  if (!isGuardFailure(err)) return err;
  const current = await getTransaction(db, id);
  if (!current) return notFound();
  if (current.version !== version) return new VersionConflict(current);
  return attempt < FX_RETRIES ? null : fxCostBusy();
}

/**
 * 外幣帳戶上還沒抓到市場匯率的估算（原幣餘額不夠、又抓不到匯率時先記 0）：整個幣別重算一次，
 * 那筆估算和之後依換匯成本計算的交易一起更新。稽核紀錄的操作者是系統。
 * 別的請求同時改了同幣別的帳戶時 guard 讓 batch 失敗，留到下次讀取再補。
 */
export async function fillPendingFxCosts(db: D1Database): Promise<void> {
  const { results } = await db
    .prepare(
      `SELECT DISTINCT a.currency
       FROM postings p
       JOIN transactions t ON t.id = p.tx_id
       JOIN accounts a ON a.id = p.account_id
       WHERE p.is_estimate = 1 AND p.fx_rate IS NULL AND t.deleted_at IS NULL
         AND a.type = 'asset' AND a.currency != 'TWD'`,
    )
    .all<{ currency: Currency }>();
  for (const { currency } of results) {
    const plan = await planRevaluation(db, currency, null, "system", new Date().toISOString());
    if (plan.statements.length === 0) continue;
    try {
      await db.batch([plan.guard, ...plan.statements]);
    } catch (err) {
      if (!isGuardFailure(err)) throw err;
    }
  }
}
