import type { Currency } from "./currency";
import { decimalsOf, fitsDecimals } from "./entry-rules";
import { ApiError, validationError } from "./errors";
import { type BookBalance, type LedgerHeader, writeLedger } from "./ledger-write";
import { decode, encode, type Encoded, type LedgerPosting } from "./postings";
import { requireBalance } from "./payment-accounts";
import { CASH_COUNT_KIND, type Source } from "./transaction-kinds";
import { requireTransaction, VersionConflict } from "./transaction-read";

export type CashCountInput = {
  actualAmount: number;
  date: string;
  dryRun: boolean;
  source: Source;
};

export type RecountInput = CashCountInput & { version: number };

export type CashCountResult = {
  bookBalance: number;
  difference: number;
  homeDifference: number | null;
  transactionId: string | null;
};

async function unrecordedCashCategory(db: D1Database): Promise<number> {
  const row = await db
    .prepare("SELECT id FROM accounts WHERE type = 'expense' AND is_system = 1 AND name = '未記錄的現金支出'")
    .first<{ id: number }>();
  if (!row) throw new Error("沒有「未記錄的現金支出」系統小類");
  return row.id;
}

type Count = Pick<CashCountResult, "bookBalance" | "difference"> & {
  accountId: number;
  guard: BookBalance | undefined;
  write: { header: LedgerHeader; entry: Encoded } | null;
};

function homeDifferenceOf(write: NonNullable<Count["write"]>, postings: LedgerPosting[]): number | null {
  const fields = decode(write.header, { postings, roles: write.entry.roles });
  if (fields.kind !== CASH_COUNT_KIND) throw new Error(`現金盤點解碼成 ${fields.kind}`);
  return fields.home;
}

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

  const entry = encode({ kind: CASH_COUNT_KIND, categoryId: await unrecordedCashCategory(db), account: { id: accountId, currency }, difference });
  return {
    accountId,
    bookBalance,
    difference,
    guard,
    write: {
      header: { kind: CASH_COUNT_KIND, date: input.date, item: "現金盤點", note: null, paymentMethod: null, actualAmount: input.actualAmount },
      entry,
    },
  };
}

export async function countCash(db: D1Database, accountId: number, input: CashCountInput): Promise<CashCountResult> {
  const id = crypto.randomUUID();
  const result = await writeLedger(
    db,
    async () => {
      const count = await planCount(db, accountId, input, null);
      const { write } = count;
      if (!write) return { write: null, context: count };
      return { write: { op: "create", txId: id, source: input.source, bookBalance: count.guard, ...write }, context: { ...count, write } };
    },
    { dryRun: input.dryRun },
  );
  switch (result.outcome) {
    case "skipped":
      return { bookBalance: result.context.bookBalance, difference: 0, homeDifference: 0, transactionId: null };
    case "exists":
      throw new Error(`現金盤點 ${id} 已經存在`);
    case "written": {
      const { bookBalance, difference, write } = result.context;
      return {
        bookBalance,
        difference,
        homeDifference: homeDifferenceOf(write, result.postings),
        transactionId: input.dryRun ? null : id,
      };
    }
  }
}

const notCashCount = () => new ApiError(400, "NOT_CASH_COUNT", "這筆交易不是現金盤點");

export async function recountCash(db: D1Database, id: string, input: RecountInput): Promise<CashCountResult> {
  const result = await writeLedger(
    db,
    async () => {
      const current = await requireTransaction(db, id);
      if (current.kind !== CASH_COUNT_KIND) throw notCashCount();
      if (current.version !== input.version) throw new VersionConflict(current);
      const count = await planCount(db, current.account.id, input, id);
      const common = { txId: id, version: input.version, source: input.source, bookBalance: count.guard };
      if (!count.write) return { write: { op: "delete", ...common }, context: count };
      return { write: { op: "update", ...common, versionFrom: "client", ...count.write }, context: count };
    },
    { dryRun: input.dryRun },
  );
  const { bookBalance, difference, write } = result.context;
  if (!write) return { bookBalance, difference, homeDifference: 0, transactionId: null };
  return { bookBalance, difference, homeDifference: homeDifferenceOf(write, result.postings), transactionId: id };
}
