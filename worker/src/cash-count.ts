import { auditChanges } from "./audit";
import { ApiError } from "./errors";
import { assertBalanced, type Posting } from "./postings";
import { addToMonthlySummary } from "./summary";
import { CASH_COUNT_KIND, OPENING_BALANCE_KIND, type Source } from "./transactions";

export type CashCountInput = {
  /** 錢包裡實際的現金金額。 */
  actualAmount: number;
  /** 盤點日：差額記在這天，帳上餘額算到這天為止。 */
  date: string;
  /** 只預覽帳上餘額和差額，不寫入。 */
  dryRun: boolean;
  source: Source;
};

export type CashCountResult = {
  /** 盤點日當天結束時的帳上餘額。 */
  bookBalance: number;
  /** 帳上餘額 − 實際金額，也就是記成「未記錄的現金支出」的金額；錢包比帳上多時是負的。 */
  difference: number;
  /** 記下的現金盤點交易；dryRun 或差額為 0 時是 null。 */
  transactionId: string | null;
};

type CashAccountRow = { is_cash: number; currency: string; opening_date: string | null };

/** 系統小類「未記錄的現金支出」，現金盤點的差額記在這裡。 */
async function unrecordedCashCategory(db: D1Database): Promise<number> {
  const row = await db
    .prepare("SELECT id FROM accounts WHERE type = 'expense' AND is_system = 1 AND name = '未記錄的現金支出'")
    .first<{ id: number }>();
  if (!row) throw new Error("沒有「未記錄的現金支出」系統小類");
  return row.id;
}

/**
 * 現金盤點（GLOSSARY「現金盤點」）：拿實際金額和盤點日的帳上餘額比，差額記成一筆 cash_count 交易，
 * 現金帳戶 −差額、「未記錄的現金支出」+差額，所以盤點後帳戶餘額等於實際金額，差額也計入月支出。
 * 帳上餘額的算法和帳戶頁一樣（期初餘額加上切換日之後的分錄），只是算到盤點日為止。
 * 外幣現金帳戶的盤點在 #14 做。
 */
export async function countCash(db: D1Database, accountId: number, input: CashCountInput): Promise<CashCountResult> {
  const account = await db
    .prepare(
      `SELECT a.is_cash, a.currency,
              (SELECT t.date FROM transactions t JOIN postings p ON p.tx_id = t.id
               WHERE p.account_id = a.id AND t.kind = '${OPENING_BALANCE_KIND}' AND t.deleted_at IS NULL) AS opening_date
       FROM accounts a WHERE a.id = ? AND a.type = 'asset'`,
    )
    .bind(accountId)
    .first<CashAccountRow>();
  if (!account) throw new ApiError(404, "NOT_FOUND", "找不到這個付款帳戶");
  if (account.is_cash !== 1) throw new ApiError(400, "NOT_CASH_ACCOUNT", "只有現金帳戶能做現金盤點");
  if (account.currency !== "TWD") throw new ApiError(400, "NOT_CASH_ACCOUNT", "還不支援外幣現金帳戶的盤點");
  if (account.opening_date !== null && input.date < account.opening_date) {
    throw new ApiError(400, "BEFORE_OPENING_DATE", `盤點日不能早於切換日 ${account.opening_date}`);
  }

  const row = await db
    .prepare(
      `SELECT COALESCE(SUM(p.amount), 0) AS balance
       FROM postings p JOIN transactions t ON t.id = p.tx_id
       WHERE p.account_id = ?1 AND t.deleted_at IS NULL AND t.date <= ?2 AND (?3 IS NULL OR t.date >= ?3)`,
    )
    .bind(accountId, input.date, account.opening_date)
    .first<{ balance: number }>();
  const bookBalance = row?.balance ?? 0;
  const difference = bookBalance - input.actualAmount;
  if (input.dryRun || difference === 0) return { bookBalance, difference, transactionId: null };

  const categoryId = await unrecordedCashCategory(db);
  const postings: Posting[] = [
    { accountId: categoryId, amount: difference },
    { accountId, amount: -difference },
  ];
  assertBalanced(postings);

  const id = crypto.randomUUID();
  const now = new Date().toISOString();
  const after = { accountId, date: input.date, actualAmount: input.actualAmount, bookBalance, amount: difference };
  await db.batch([
    db
      .prepare(
        `INSERT INTO transactions (id, kind, date, item, source, created_at, updated_at)
         VALUES (?, '${CASH_COUNT_KIND}', ?, '現金盤點', ?, ?, ?)`,
      )
      .bind(id, input.date, input.source, now, now),
    ...postings.map((p) =>
      db.prepare("INSERT INTO postings (tx_id, account_id, amount) VALUES (?, ?, ?)").bind(id, p.accountId, p.amount),
    ),
    ...addToMonthlySummary(db, input.date, postings),
    ...auditChanges(db, id, null, after, "新增", input.source, now),
  ]);
  return { bookBalance, difference, transactionId: id };
}
