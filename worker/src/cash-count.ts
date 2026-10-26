import { type AuditSnapshot, auditChanges } from "./audit";
import type { Currency } from "./currency";
import { ApiError, validationError } from "./errors";
import { fxCostBusy, planRevaluation } from "./fx-cost";
import { requireBalance } from "./payment-accounts";
import { assertBalanced, type Posting } from "./postings";
import { addToMonthlySummary, removeFromMonthlySummary } from "./summary";
import { afterGuardFailure, FX_RETRIES, guardVersion, isGuardFailure } from "./ledger-write";
import { CASH_COUNT_KIND, type Source } from "./transaction-kinds";
import { type CashCountTransaction, requireTransaction, VersionConflict } from "./transaction-read";
import { deleteTransaction } from "./transactions";

export type CashCountInput = {
  /** 錢包裡實際的現金金額，幣別是帳戶的幣別。 */
  actualAmount: number;
  /** 盤點日：差額記在這天，帳上餘額算到這天為止。 */
  date: string;
  /** 只預覽帳上餘額和差額，不寫入。 */
  dryRun: boolean;
  source: Source;
};

/** 修改一筆現金盤點：改實際金額或盤點日，version 是用戶端看到的版本。 */
export type RecountInput = CashCountInput & { version: number };

export type CashCountResult = {
  /** 盤點日當天結束時的帳上餘額；外幣帳戶是原幣餘額。修改時不算這筆盤點自己。 */
  bookBalance: number;
  /** 帳上餘額 − 實際金額，幣別是帳戶的幣別；錢包比帳上多時是負的。 */
  difference: number;
  /**
   * 記成「未記錄的現金支出」的台幣金額：台幣帳戶就是 difference，外幣帳戶依盤點日的換匯成本換算
   * （沒有換匯成本時用市場匯率）；市場匯率也抓不到時是 null，之後補算。
   */
  homeDifference: number | null;
  /** 記下的現金盤點交易；dryRun、差額為 0（修改時是刪掉了）時是 null。 */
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

/** 寫入一筆盤點要用的語句；差額是 0 時沒有。 */
type CountWrite = {
  /** 換匯成本重算的 guard，放在 batch 最前面。 */
  guards: D1PreparedStatement[];
  postings: Posting[];
  inserts: D1PreparedStatement[];
  after: AuditSnapshot;
  /** 同幣別外幣帳戶裡其他交易的重算。 */
  revaluations: D1PreparedStatement[];
};

type CountPlan = Omit<CashCountResult, "transactionId"> & { write: CountWrite | null };

/**
 * 現金盤點（GLOSSARY「現金盤點」）：拿實際金額和盤點日的帳上餘額比，差額記成一筆 cash_count 交易，
 * 現金帳戶 −差額、「未記錄的現金支出」+差額，所以盤點後帳戶餘額等於實際金額，差額也計入月支出。
 * 帳上餘額和帳戶頁共用 queryBalances（期初餘額加上切換日之後的分錄），只是算到盤點日為止；修改時不算 txId 自己。
 * 外幣現金帳戶比的是原幣餘額，差額依換匯成本換算成台幣，和付款一樣跟著換匯成本重算。
 */
async function planCount(
  db: D1Database,
  accountId: number,
  input: Pick<CashCountInput, "actualAmount" | "date" | "source">,
  tx: { id: string; createdAt: string; now: string; editing: boolean },
): Promise<CountPlan> {
  const account = await requireBalance(db, accountId, input.date, tx.editing ? tx.id : null);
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
  if (difference === 0) return { bookBalance, difference, homeDifference: 0, write: null };

  const fx = foreign
    ? await planRevaluation(
        db,
        currency,
        {
          txId: tx.id,
          legs: [{ txId: tx.id, accountId, date: input.date, createdAt: tx.createdAt, opening: false, orig: -difference, fixed: null }],
        },
        input.source,
        tx.now,
      )
    : null;
  // 現金帳戶那邊是 −差額；抓不到市場匯率時台幣金額先記 0。
  const homeDifference = fx ? (fx.own && fx.own.rate !== null ? -fx.own.amount : null) : difference;

  const recorded = homeDifference ?? 0;
  const categoryId = await unrecordedCashCategory(db);
  const postings: Posting[] = [
    { accountId: categoryId, amount: recorded },
    { accountId, amount: -recorded },
  ];
  assertBalanced(postings);

  const own = fx?.own;
  const inserts = postings.map((p) =>
    db
      .prepare(
        `INSERT INTO postings (tx_id, account_id, amount, orig_currency, orig_amount, fx_rate, is_estimate)
         VALUES (?, ?, ?, ?, ?, ?, ?)`,
      )
      .bind(
        tx.id,
        p.accountId,
        p.amount,
        foreign ? currency : null,
        foreign ? (p.accountId === accountId ? -difference : difference) : null,
        own?.rate ?? null,
        own?.isEstimate ? 1 : 0,
      ),
  );
  const after = { accountId, date: input.date, actualAmount: input.actualAmount, bookBalance, amount: difference };
  return {
    bookBalance,
    difference,
    homeDifference,
    write: {
      guards: fx ? [fx.guard] : [],
      postings,
      inserts,
      after: foreign ? { ...after, homeAmount: recorded } : after,
      revaluations: fx?.statements ?? [],
    },
  };
}

/** 新增一筆現金盤點：差額不是 0 時記下一筆交易。 */
export async function countCash(
  db: D1Database,
  accountId: number,
  input: CashCountInput,
  attempt = 1,
): Promise<CashCountResult> {
  const id = crypto.randomUUID();
  const now = new Date().toISOString();
  const { write, ...result } = await planCount(db, accountId, input, { id, createdAt: now, now, editing: false });
  if (input.dryRun || !write) return { ...result, transactionId: null };

  try {
    await db.batch([
      ...write.guards,
      db
        .prepare(
          `INSERT INTO transactions (id, kind, date, item, source, actual_amount, created_at, updated_at)
           VALUES (?, '${CASH_COUNT_KIND}', ?, '現金盤點', ?, ?, ?, ?)`,
        )
        .bind(id, input.date, input.source, input.actualAmount, now, now),
      ...write.inserts,
      ...addToMonthlySummary(db, input.date, write.postings),
      ...auditChanges(db, id, null, write.after, "新增", input.source, now),
      ...write.revaluations,
    ]);
  } catch (err) {
    if (!isGuardFailure(err)) throw err;
    if (attempt >= FX_RETRIES) throw fxCostBusy();
    return countCash(db, accountId, input, attempt + 1);
  }
  return { ...result, transactionId: id };
}

/** 修改前那筆盤點的稽核欄位，和 planCount 的 after 對得上。 */
function snapshotOf(tx: CashCountTransaction): AuditSnapshot {
  const difference = tx.foreign?.amount ?? tx.amount ?? 0;
  const before = {
    accountId: tx.account.id,
    date: tx.date,
    actualAmount: tx.actualAmount,
    bookBalance: Math.round((tx.actualAmount + difference) * 100) / 100,
    amount: difference,
  };
  return tx.foreign ? { ...before, homeAmount: tx.amount ?? 0 } : before;
}

const notCashCount = () => new ApiError(400, "NOT_CASH_COUNT", "這筆交易不是現金盤點");

/**
 * 修改一筆現金盤點：改的是實際金額和盤點日，差額依新盤點日的帳上餘額（不含這筆）重算，所以盤點後的餘額仍等於
 * 實際金額。分錄整組換掉，月份彙總先扣掉原本的、再加上新的。重算出的差額是 0 時，這筆盤點沒有意義，直接刪除。
 */
export async function recountCash(db: D1Database, id: string, input: RecountInput): Promise<CashCountResult> {
  for (let attempt = 1; ; attempt++) {
    const current = await requireTransaction(db, id);
    if (current.kind !== CASH_COUNT_KIND) throw notCashCount();
    if (current.version !== input.version) throw new VersionConflict(current);

    const now = new Date().toISOString();
    const { write, ...result } = await planCount(db, current.account.id, input, {
      id,
      createdAt: current.createdAt,
      now,
      editing: true,
    });
    if (input.dryRun) return { ...result, transactionId: write ? id : null };
    if (!write) {
      await deleteTransaction(db, id, { version: input.version, source: input.source });
      return { ...result, transactionId: null };
    }

    try {
      await db.batch([
        guardVersion(db, id, input.version),
        ...write.guards,
        removeFromMonthlySummary(db, current.date, id),
        db
          .prepare(
            `UPDATE transactions SET date = ?, actual_amount = ?, version = version + 1, updated_at = ?
             WHERE id = ? AND version = ?`,
          )
          .bind(input.date, input.actualAmount, now, id, input.version),
        db.prepare("DELETE FROM postings WHERE tx_id = ?").bind(id),
        ...write.inserts,
        ...addToMonthlySummary(db, input.date, write.postings),
        ...auditChanges(db, id, snapshotOf(current), write.after, "修改", input.source, now),
        ...write.revaluations,
      ]);
      return { ...result, transactionId: id };
    } catch (err) {
      const failure = await afterGuardFailure(db, id, input.version, err, attempt);
      if (failure) throw failure;
    }
  }
}
