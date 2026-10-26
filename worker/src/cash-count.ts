import type { AuditSnapshot } from "./audit";
import type { Currency } from "./currency";
import { decimalsOf, fitsDecimals } from "./entry-rules";
import { ApiError, validationError } from "./errors";
import { type BookBalance, type LedgerHeader, type LedgerPosting, writeLedger } from "./ledger-write";
import { requireBalance } from "./payment-accounts";
import { CASH_COUNT_KIND, type Source } from "./transaction-kinds";
import { type CashCountTransaction, requireTransaction, VersionConflict } from "./transaction-read";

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

/**
 * 盤點出的差額和要寫入的東西；差額是 0 時沒有 write。guard 是台幣帳戶讀到的帳上餘額，寫入（含修改後差額為 0 的刪除）
 * 都帶著它；外幣帳戶是 undefined。
 */
type Count = Pick<CashCountResult, "bookBalance" | "difference"> & {
  accountId: number;
  guard: BookBalance | undefined;
  write: { header: LedgerHeader; postings: LedgerPosting[]; after: (postings: LedgerPosting[]) => AuditSnapshot } | null;
};

/**
 * 記成「未記錄的現金支出」的台幣金額：現金帳戶那邊的相反數。外幣帳戶抓不到市場匯率時是 null（台幣金額先記 0）。
 * postings 是換匯成本算完之後的分錄。
 */
function homeDifferenceOf(postings: LedgerPosting[], accountId: number): number | null {
  const account = postings.find((p) => p.accountId === accountId);
  if (!account) throw new Error(`現金盤點沒有現金帳戶 ${accountId} 的分錄`);
  return account.foreign && account.foreign.rate === null ? null : -account.amount;
}

/**
 * 現金盤點（GLOSSARY「現金盤點」）：拿實際金額和盤點日的帳上餘額比，差額記成一筆 cash_count 交易，
 * 現金帳戶 −差額、「未記錄的現金支出」+差額，所以盤點後帳戶餘額等於實際金額，差額也計入月支出。
 * 帳上餘額和帳戶頁共用 queryBalances（期初餘額加上切換日之後的分錄），只是算到盤點日為止；修改時不算 editing 自己。
 * 外幣現金帳戶比的是原幣餘額，現金帳戶那邊是外幣腳，台幣金額和付款一樣依換匯成本計算，由「未記錄的現金支出」吸收差額。
 * 台幣帳戶把讀到的帳上餘額交給 writeLedger 當 guard，讀完到寫入之間同帳戶記進別的交易時重讀再算；
 * 外幣帳戶由換匯成本重算的 guard 擋住。
 */
async function planCount(
  db: D1Database,
  accountId: number,
  input: Pick<CashCountInput, "actualAmount" | "date">,
  editing: string | null,
): Promise<Count> {
  const account = await requireBalance(db, accountId, input.date, editing);
  if (!account.isCash) throw new ApiError(400, "NOT_CASH_ACCOUNT", "只有現金帳戶能做現金盤點");
  if (account.archived) throw new ApiError(409, "ARCHIVED_ACCOUNT", "封存的帳戶不能做現金盤點，請先取消封存");
  const openingDate = account.openingBalance?.date;
  if (openingDate && input.date < openingDate) {
    throw new ApiError(400, "BEFORE_OPENING_DATE", `盤點日不能早於切換日 ${openingDate}`);
  }
  const currency = account.currency as Currency;
  const foreign = account.foreign !== null;
  if (!fitsDecimals(input.actualAmount, decimalsOf(currency))) throw validationError("台幣的實際金額必須是整數");

  const bookBalance = account.foreign?.amount ?? account.balance;
  const difference = Math.round((bookBalance - input.actualAmount) * 100) / 100;
  const guard = foreign ? undefined : { accountId, until: input.date, amount: bookBalance };
  if (difference === 0) return { accountId, bookBalance, difference, guard, write: null };

  // 外幣帳戶的台幣金額由 writeLedger 依換匯成本填入。
  const side = (amount: number) =>
    foreign
      ? { amount: 0, foreign: { currency, amount, rate: null }, isEstimate: false }
      : { amount, foreign: null, isEstimate: false };
  const postings: LedgerPosting[] = [
    { accountId: await unrecordedCashCategory(db), ...side(difference), plug: true },
    { accountId, ...side(-difference), fxLeg: foreign },
  ];
  const after = { accountId, date: input.date, actualAmount: input.actualAmount, bookBalance, amount: difference };
  return {
    accountId,
    bookBalance,
    difference,
    guard,
    write: {
      header: { kind: CASH_COUNT_KIND, date: input.date, item: "現金盤點", note: null, paymentMethod: null, actualAmount: input.actualAmount },
      postings,
      after: (written) => (foreign ? { ...after, homeAmount: homeDifferenceOf(written, accountId) ?? 0 } : after),
    },
  };
}

/** 重算出的差額是 0：新增時不記交易。 */
class NothingToCount extends Error {}

/** 新增一筆現金盤點：差額不是 0 時記下一筆交易。 */
export async function countCash(db: D1Database, accountId: number, input: CashCountInput): Promise<CashCountResult> {
  const id = crypto.randomUUID();
  let count: Count | undefined;
  try {
    const result = await writeLedger(
      db,
      async () => {
        count = await planCount(db, accountId, input, null);
        if (!count.write) throw new NothingToCount();
        return { op: "create", txId: id, source: input.source, bookBalance: count.guard, ...count.write };
      },
      { dryRun: input.dryRun },
    );
    // 用 crypto.randomUUID() 的 id 不會已經存在。
    if (result === "exists") throw new Error(`現金盤點 ${id} 已經存在`);
    const { bookBalance, difference } = count!;
    return {
      bookBalance,
      difference,
      homeDifference: homeDifferenceOf(result.postings, accountId),
      transactionId: input.dryRun ? null : id,
    };
  } catch (err) {
    if (!(err instanceof NothingToCount) || !count) throw err;
    return { bookBalance: count.bookBalance, difference: 0, homeDifference: 0, transactionId: null };
  }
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
 * 實際金額。分錄整組換掉。重算出的差額是 0 時，這筆盤點沒有意義，直接刪除。
 */
export async function recountCash(db: D1Database, id: string, input: RecountInput): Promise<CashCountResult> {
  let count: Count | undefined;
  const result = await writeLedger(
    db,
    async () => {
      const current = await requireTransaction(db, id);
      if (current.kind !== CASH_COUNT_KIND) throw notCashCount();
      if (current.version !== input.version) throw new VersionConflict(current);
      count = await planCount(db, current.account.id, input, id);
      const common = { txId: id, version: input.version, source: input.source, bookBalance: count.guard };
      if (!count.write) return { op: "delete", ...common };
      return { op: "update", ...common, versionFrom: "client", ...count.write, before: snapshotOf(current) };
    },
    { dryRun: input.dryRun },
  );
  if (result === "exists" || !count) throw new Error(`修改現金盤點 ${id} 沒有寫入`);
  const { accountId, bookBalance, difference, write } = count;
  if (!write) return { bookBalance, difference, homeDifference: 0, transactionId: null };
  return { bookBalance, difference, homeDifference: homeDifferenceOf(result.postings, accountId), transactionId: id };
}
