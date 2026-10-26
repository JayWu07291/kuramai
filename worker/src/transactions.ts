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

// web 從這裡拿交易的型別。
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
  /** 沒帶時用全域上次使用的付款帳戶。 */
  paymentAccountId: number | null;
  /** 只有支出有付款方式。沒帶時用預設值，或帳戶允許的第一個。 */
  paymentMethod: PaymentMethod | null;
  /**
   * amount 的幣別，沒帶時是台幣。外幣時 amount 是原幣金額：從台幣銀行帳戶刷卡或轉帳的支出，
   * 台幣金額依交易日匯率估算（GLOSSARY「估算金額」）；從外幣帳戶付的支出，幣別固定是帳戶的幣別，
   * 台幣金額依換匯成本計算（GLOSSARY「換匯成本」）。
   */
  currency: Currency;
  /**
   * 從台幣銀行帳戶用電子支付付外幣時，App 顯示實際扣的台幣金額（GLOSSARY「電子支付」），照實記，不是估算。
   * 只有這種交易要帶，其他交易是 null。
   */
  homeAmount: number | null;
};

/**
 * 轉帳：轉出和轉入必須是兩個不同的付款帳戶，amount 是付出的金額（轉出帳戶的幣別）。
 * 兩個帳戶幣別不同時是兌換（GLOSSARY「兌換」），toAmount 是換到的金額（轉入帳戶的幣別）；幣別相同時是 null。
 */
export type NewTransfer = NewCommon & {
  kind: "transfer";
  fromAccountId: number;
  toAccountId: number;
  toAmount: number | null;
};

export type NewTransaction = NewCategorized | NewTransfer;

/** 使用者可以修改的欄位：支出和收入用小類和付款帳戶，轉帳用轉出和轉入帳戶。 */
export type TransactionFields = Omit<NewCategorized, "id" | "source" | "kind"> &
  Pick<NewTransfer, "fromAccountId" | "toAccountId" | "toAmount"> & { kind: Kind };

/** 修改交易：version 是用戶端看到的版本；只帶要改的欄位。 */
export type TransactionPatch = Partial<TransactionFields> & { version: number; source: Source };

/** 記帳規則（entry-rules.ts）說不能記時，原因代碼就是 API 的錯誤碼。 */
const ruleError = ({ code, message }: EntryProblem) => new ApiError(400, code, message);

function allowedOrThrow(rule: EntryRule): EntryAllowed {
  if (!rule.ok) throw ruleError(rule);
  return rule;
}

/** 台幣金額必須是整數；外幣金額最多兩位小數由欄位檢查負責。 */
function assertDecimals(amount: number, decimals: number): void {
  if (!fitsDecimals(amount, decimals)) throw validationError("台幣金額必須是整數");
}

/** 系統小類「匯兌損益」：外幣換回台幣時，實收台幣和換匯成本的差額記在這裡。 */
async function fxGainLossCategory(db: D1Database): Promise<number> {
  const row = await db
    .prepare("SELECT id FROM accounts WHERE type = 'expense' AND is_system = 1 AND name = '匯兌損益'")
    .first<{ id: number }>();
  if (!row) throw new Error("沒有「匯兌損益」系統小類");
  return row.id;
}

/** 小類：沒有封存，或是交易原本就記在上面。 */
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

/**
 * 修改交易時原本的樣子：沒帶付款方式時沿用原本的付款方式；原本就記在上面的付款帳戶和小類封存了也可以留著，
 * 封存的付款帳戶和小類上的舊交易才改得了。accountIds 是原本的付款帳戶和小類。新增時是 NEW_TRANSACTION。
 */
type Original = { method: PaymentMethod | null; accountIds: number[] };

const NEW_TRANSACTION: Original = { method: null, accountIds: [] };

/** 付款帳戶：沒有封存，或是交易原本就記在上面。 */
const usableAccount = (db: D1Database, id: number, original: Original) =>
  findPaymentAccount(db, id, original.accountIds.includes(id));

/**
 * 轉帳的兩個帳戶：都是沒有封存的付款帳戶，組合由記帳規則檢查（不同帳戶；幣別不同時是兌換，其中一邊必須是台幣）。
 */
async function transferAccounts(
  db: D1Database,
  fromId: number,
  toId: number,
  original: Original,
): Promise<{ from: AccountSummary; to: AccountSummary; rule: EntryAllowed }> {
  // 同一個帳戶不用查 D1 就知道，先擋下，帳戶封存或不存在時也回 SAME_ACCOUNT。
  const same = sameAccountProblem(fromId, toId);
  if (same) throw ruleError(same);
  const [from, to] = await Promise.all([usableAccount(db, fromId, original), usableAccount(db, toId, original)]);
  if (!from || !to) throw new ApiError(400, "INVALID_PAYMENT_ACCOUNT", "轉出和轉入都必須是沒有封存的付款帳戶");
  return { from, to, rule: allowedOrThrow(entryRule({ kind: "transfer", from, to })) };
}

/**
 * 決定交易記在哪個付款帳戶、用什麼付款方式。沒帶付款方式時用原本的付款方式，不合帳戶的規則時改用帳戶允許的第一個；
 * 帶了不合規則的付款方式由記帳規則擋下。
 */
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

/**
 * 檢查欄位並算出要寫入的分錄和付款方式。驗證照記帳規則和 D1，分錄的版型交給 codec（postings.ts）；
 * 外幣腳的台幣金額由 ledger-write.ts 依換匯成本填入。
 */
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

/** 交易表頭：記在交易上的欄位。 */
const headerOf = (fields: Fields, method: PaymentMethod | null): LedgerHeader => ({
  kind: fields.kind,
  date: fields.date,
  item: fields.item,
  note: fields.note,
  paymentMethod: method,
  actualAmount: null,
  tagIds: fields.tagIds,
});

/**
 * 新增一筆交易。id 是用戶端產生的冪等鍵：同一個 id 重送時，
 * 回傳已存在的那一筆（created = false），不會新增第二筆。
 */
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
  // 兩個重送同時抵達時，後到的那個撞上主鍵，改回傳先寫入的那一筆。
  return { transaction, created: result.outcome !== "exists" };
}

/** 原本記在上面的付款帳戶和小類。 */
const originalOf = (current: Transaction): Original =>
  current.kind === "transfer"
    ? { method: null, accountIds: [current.fromAccount.id, current.toAccount.id] }
    : current.kind === CASH_COUNT_KIND
      ? { method: null, accountIds: [current.account.id, current.category.id] }
      : { method: current.paymentMethod, accountIds: [current.paymentAccount.id, current.category.id] };

/**
 * 修改交易：沒帶的欄位維持原本的值，分錄和標籤整組換掉。月份彙總先扣掉原本的分錄（原本交易日的月份），
 * 再加上新的分錄（新交易日的月份），所以改交易日跨月、改金額、改小類都正確。
 */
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

/** 軟刪除：交易和分錄留著，月份彙總扣掉它的分錄，外幣帳戶裡之後的付款重算。回傳刪除後的版本。 */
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
