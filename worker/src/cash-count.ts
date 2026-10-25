import { auditChanges } from "./audit";
import type { Currency } from "./currency";
import { ApiError, validationError } from "./errors";
import { fxCostBusy, planRevaluation } from "./fx-cost";
import { requireBalance } from "./payment-accounts";
import { assertBalanced, type Posting } from "./postings";
import { addToMonthlySummary } from "./summary";
import { CASH_COUNT_KIND, FX_RETRIES, isGuardFailure, type Source } from "./transactions";

export type CashCountInput = {
  /** 錢包裡實際的現金金額，幣別是帳戶的幣別。 */
  actualAmount: number;
  /** 盤點日：差額記在這天，帳上餘額算到這天為止。 */
  date: string;
  /** 只預覽帳上餘額和差額，不寫入。 */
  dryRun: boolean;
  source: Source;
};

export type CashCountResult = {
  /** 盤點日當天結束時的帳上餘額；外幣帳戶是原幣餘額。 */
  bookBalance: number;
  /** 帳上餘額 − 實際金額，幣別是帳戶的幣別；錢包比帳上多時是負的。 */
  difference: number;
  /**
   * 記成「未記錄的現金支出」的台幣金額：台幣帳戶就是 difference，外幣帳戶依盤點日的換匯成本換算
   * （沒有換匯成本時用市場匯率）；市場匯率也抓不到時是 null，之後補算。
   */
  homeDifference: number | null;
  /** 記下的現金盤點交易；dryRun 或差額為 0 時是 null。 */
  transactionId: string | null;
};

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
 * 帳上餘額和帳戶頁共用 queryBalances（期初餘額加上切換日之後的分錄），只是算到盤點日為止。
 * 外幣現金帳戶比的是原幣餘額，差額依換匯成本換算成台幣，和付款一樣跟著換匯成本重算。
 */
export async function countCash(
  db: D1Database,
  accountId: number,
  input: CashCountInput,
  attempt = 1,
): Promise<CashCountResult> {
  const account = await requireBalance(db, accountId, input.date);
  if (!account.isCash) throw new ApiError(400, "NOT_CASH_ACCOUNT", "只有現金帳戶能做現金盤點");
  if (account.archived) throw new ApiError(409, "ARCHIVED_ACCOUNT", "封存的帳戶不能做現金盤點，請先取消封存");
  const openingDate = account.openingBalance?.date;
  if (openingDate && input.date < openingDate) {
    throw new ApiError(400, "BEFORE_OPENING_DATE", `盤點日不能早於切換日 ${openingDate}`);
  }
  const currency = account.currency as Currency;
  const foreign = account.foreign !== null;
  if (!foreign && !Number.isSafeInteger(input.actualAmount)) throw validationError("台幣的實際金額必須是整數");

  const bookBalance = account.foreign?.amount ?? account.balance;
  const difference = Math.round((bookBalance - input.actualAmount) * 100) / 100;
  if (difference === 0) return { bookBalance, difference, homeDifference: 0, transactionId: null };

  const id = crypto.randomUUID();
  const now = new Date().toISOString();
  const fx = foreign
    ? await planRevaluation(
        db,
        currency,
        {
          txId: id,
          legs: [{ txId: id, accountId, date: input.date, createdAt: now, opening: false, orig: -difference, fixed: null }],
        },
        input.source,
        now,
      )
    : null;
  // 現金帳戶那邊是 −差額；抓不到市場匯率時台幣金額先記 0。
  const homeDifference = fx ? (fx.own && fx.own.rate !== null ? -fx.own.amount : null) : difference;
  if (input.dryRun) return { bookBalance, difference, homeDifference, transactionId: null };

  const recorded = homeDifference ?? 0;
  const categoryId = await unrecordedCashCategory(db);
  const postings: Posting[] = [
    { accountId: categoryId, amount: recorded },
    { accountId, amount: -recorded },
  ];
  assertBalanced(postings);

  const after = { accountId, date: input.date, actualAmount: input.actualAmount, bookBalance, amount: difference };
  const own = fx?.own;
  try {
    await db.batch([
      ...(fx ? [fx.guard] : []),
      db
        .prepare(
          `INSERT INTO transactions (id, kind, date, item, source, created_at, updated_at)
           VALUES (?, '${CASH_COUNT_KIND}', ?, '現金盤點', ?, ?, ?)`,
        )
        .bind(id, input.date, input.source, now, now),
      ...postings.map((p) =>
        db
          .prepare(
            `INSERT INTO postings (tx_id, account_id, amount, orig_currency, orig_amount, fx_rate, is_estimate)
             VALUES (?, ?, ?, ?, ?, ?, ?)`,
          )
          .bind(
            id,
            p.accountId,
            p.amount,
            foreign ? currency : null,
            foreign ? (p.accountId === accountId ? -difference : difference) : null,
            own?.rate ?? null,
            own?.isEstimate ? 1 : 0,
          ),
      ),
      ...addToMonthlySummary(db, input.date, postings),
      ...auditChanges(db, id, null, foreign ? { ...after, homeAmount: recorded } : after, "新增", input.source, now),
      ...(fx?.statements ?? []),
    ]);
  } catch (err) {
    if (!isGuardFailure(err)) throw err;
    if (attempt >= FX_RETRIES) throw fxCostBusy();
    return countCash(db, accountId, input, attempt + 1);
  }
  return { bookBalance, difference, homeDifference, transactionId: id };
}
