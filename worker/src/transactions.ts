import { defaultPayment, findPaymentAccount } from "./accounts";
import { type Currency, HOME_CURRENCY } from "./currency";
import {
  type AccountSummary, type CategorizedMode, decimalsOf, type EntryAllowed, type EntryProblem, entryRule, type EntryRule, fitsDecimals,
  sameAccountProblem, type TransferMode,
} from "./entry-rules";
import { ApiError, validationError } from "./errors";
import { rateFor } from "./fx-rate";
import { type LedgerHeader, writeLedger } from "./ledger-write";
import { fitMethod, type PaymentMethod } from "./payment";
import { encode, type Encoded } from "./postings";
import { assertTagsExist } from "./tags";
import { type Fields, resolveFields } from "./transaction-fields";
import { CASH_COUNT_KIND, type CategoryKind, type Kind, type Source } from "./transaction-kinds";
import { getTransaction, requireTransaction, type Transaction, VersionConflict } from "./transaction-read";

export type { CategoryKind, Kind, Source } from "./transaction-kinds";
export type * from "./transaction-read";

type NewCommon = {
  id: string;
  date: string;
  item: string;
  note: string | null;
  amount: number;
  tagIds: number[];
  source: Source;
};

export type NewCategorized = NewCommon & {
  kind: CategoryKind;
  categoryId: number;
  paymentAccountId: number | null;
  paymentMethod: PaymentMethod | null;
  currency: Currency;
  homeAmount: number | null;
};

export type NewTransfer = NewCommon & {
  kind: "transfer";
  fromAccountId: number;
  toAccountId: number;
  toAmount: number | null;
};

export type NewTransaction = NewCategorized | NewTransfer;

export type TransactionFields = Omit<NewCategorized, "id" | "source" | "kind"> &
  Pick<NewTransfer, "fromAccountId" | "toAccountId" | "toAmount"> & { kind: Kind };

export type TransactionPatch = Partial<TransactionFields> & { version: number; source: Source };

const ruleError = ({ code, message }: EntryProblem) => new ApiError(400, code, message);

function allowedOrThrow(rule: EntryRule): EntryAllowed {
  if (!rule.ok) throw ruleError(rule);
  return rule;
}

function assertDecimals(amount: number, decimals: number): void {
  if (!fitsDecimals(amount, decimals)) throw validationError("台幣金額必須是整數");
}

async function fxGainLossCategory(db: D1Database): Promise<number> {
  const row = await db
    .prepare("SELECT id FROM accounts WHERE type = 'expense' AND is_system = 1 AND name = '匯兌損益'")
    .first<{ id: number }>();
  if (!row) throw new Error("沒有「匯兌損益」系統小類");
  return row.id;
}

async function assertCategory(db: D1Database, kind: CategoryKind, id: number, original: Original): Promise<void> {
  const row = await db
    .prepare(
      `SELECT 1 FROM accounts
       WHERE id = ? AND type = ? AND is_group = 0 AND (archived_at IS NULL OR ?)`,
    )
    .bind(id, kind, original.accountIds.includes(id) ? 1 : 0)
    .first();
  if (!row) {
    const message = kind === "income" ? "收入必須記在一個收入小類上" : "支出必須記在一個支出小類上";
    throw new ApiError(400, "INVALID_CATEGORY", message);
  }
}

type Original = { method: PaymentMethod | null; accountIds: number[] };

const NEW_TRANSACTION: Original = { method: null, accountIds: [] };

const usableAccount = (db: D1Database, id: number, original: Original) =>
  findPaymentAccount(db, id, original.accountIds.includes(id));

async function transferAccounts(
  db: D1Database,
  fromId: number,
  toId: number,
  original: Original,
): Promise<{ from: AccountSummary; to: AccountSummary; rule: EntryAllowed }> {
  const same = sameAccountProblem(fromId, toId);
  if (same) throw ruleError(same);
  const [from, to] = await Promise.all([usableAccount(db, fromId, original), usableAccount(db, toId, original)]);
  if (!from || !to) throw new ApiError(400, "INVALID_PAYMENT_ACCOUNT", "轉出和轉入都必須是沒有封存的付款帳戶");
  return { from, to, rule: allowedOrThrow(entryRule({ kind: "transfer", from, to })) };
}

async function resolvePayment(
  db: D1Database,
  input: Pick<NewCategorized, "kind" | "paymentAccountId" | "paymentMethod">,
  original: Original,
): Promise<{ account: AccountSummary; method: PaymentMethod | null }> {
  let account: AccountSummary | null;
  let fallback: PaymentMethod | null = original.method;
  if (input.paymentAccountId === null) {
    const d = await defaultPayment(db, input.kind);
    account = d.account;
    fallback = d.method;
  } else {
    account = await usableAccount(db, input.paymentAccountId, original);
    if (!account) throw new ApiError(400, "INVALID_PAYMENT_ACCOUNT", "必須選擇一個沒有封存的付款帳戶");
  }
  if (input.kind === "income") return { account, method: null };
  return { account, method: input.paymentMethod ?? fitMethod(account.isCash, fallback) };
}

async function prepareWrite(
  db: D1Database,
  fields: Fields,
  original: Original,
): Promise<{ entry: Encoded; method: PaymentMethod | null }> {
  await assertTagsExist(db, fields.tagIds);
  if (fields.kind === "transfer") {
    const { from, to, rule } = await transferAccounts(db, fields.fromAccountId, fields.toAccountId, original);
    assertDecimals(fields.amount, rule.decimals);
    if (rule.second === null) {
      if (fields.toAmount !== null) throw validationError("幣別相同的轉帳沒有換到的金額");
    } else {
      if (fields.toAmount === null) {
        throw validationError(`轉出帳戶是 ${from.currency}、轉入帳戶是 ${to.currency}，兌換要帶換到的金額`);
      }
      assertDecimals(fields.toAmount, rule.second.decimals);
    }
    const mode = rule.mode as TransferMode;
    const backToHome = mode === "exchange" && from.currency !== HOME_CURRENCY;
    const entry = encode(
      { kind: "transfer", mode, from, to, amount: fields.amount, toAmount: fields.toAmount },
      backToHome ? { fxGainLossId: await fxGainLossCategory(db) } : {},
    );
    return { entry, method: null };
  }
  assertDecimals(fields.amount, decimalsOf(fields.currency));
  await assertCategory(db, fields.kind, fields.categoryId, original);
  const { account, method } = await resolvePayment(db, fields, original);
  const rule = allowedOrThrow(entryRule({ kind: fields.kind, account, method, currency: fields.currency }));
  const mode = rule.mode as CategorizedMode;
  const paid = mode === "paid";
  if (paid !== (fields.homeAmount !== null)) {
    throw validationError(
      paid ? "用電子支付付外幣時要帶 App 顯示的實際台幣金額" : "只有從台幣銀行帳戶用電子支付付外幣時才帶實際台幣金額",
    );
  }
  const { kind, categoryId, amount, currency, homeAmount } = fields;
  const entry = encode(
    { kind, mode, categoryId, account, amount, currency, homeAmount },
    mode === "estimate" ? { rate: await rateFor(db, currency, fields.date) } : {},
  );
  return { entry, method };
}

const headerOf = (fields: Fields, method: PaymentMethod | null): LedgerHeader => ({
  kind: fields.kind,
  date: fields.date,
  item: fields.item,
  note: fields.note,
  paymentMethod: method,
  actualAmount: null,
  tagIds: fields.tagIds,
});

export async function createTransaction(
  db: D1Database,
  input: NewTransaction,
): Promise<{ transaction: Transaction; created: boolean }> {
  const existing = await getTransaction(db, input.id);
  if (existing) return { transaction: existing, created: false };

  const { id: _id, source: _source, ...fields } = input;
  const result = await writeLedger(db, async () => {
    const { entry, method } = await prepareWrite(db, fields, NEW_TRANSACTION);
    return {
      write: { op: "create", txId: input.id, source: input.source, header: headerOf(fields, method), entry },
      context: null,
    };
  });
  const transaction = await getTransaction(db, input.id);
  if (!transaction) throw new Error(`交易 ${input.id} 已經存在或剛寫入，卻讀不到`);
  return { transaction, created: result.outcome !== "exists" };
}

const originalOf = (current: Transaction): Original =>
  current.kind === "transfer"
    ? { method: null, accountIds: [current.fromAccount.id, current.toAccount.id] }
    : current.kind === CASH_COUNT_KIND
      ? { method: null, accountIds: [current.account.id, current.category.id] }
      : { method: current.paymentMethod, accountIds: [current.paymentAccount.id, current.category.id] };

export async function updateTransaction(db: D1Database, id: string, patch: TransactionPatch): Promise<Transaction> {
  await writeLedger(db, async () => {
    const current = await requireTransaction(db, id);
    if (current.kind === CASH_COUNT_KIND) {
      throw new ApiError(400, "NOT_EDITABLE", "現金盤點要改錢包的實際金額，差額由系統重算");
    }
    if (current.version !== patch.version) throw new VersionConflict(current);
    const { version: _version, source: _source, ...provided } = patch;
    const next = resolveFields(provided, current);
    const { entry, method } = await prepareWrite(db, next, originalOf(current));
    return {
      write: {
        op: "update",
        txId: id,
        version: patch.version,
        versionFrom: "client",
        source: patch.source,
        header: headerOf(next, method),
        entry,
      },
      context: null,
    };
  });
  return requireTransaction(db, id);
}

export async function deleteTransaction(
  db: D1Database,
  id: string,
  { version, source }: { version: number; source: Source },
): Promise<Transaction> {
  const result = await writeLedger(db, async () => {
    const current = await requireTransaction(db, id);
    if (current.version !== version) throw new VersionConflict(current);
    return { write: { op: "delete", txId: id, version, source }, context: current };
  });
  return { ...result.context, version: version + 1, updatedAt: result.now };
}
