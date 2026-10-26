import { defaultPayment, findPaymentAccount } from "./accounts";
import { type AuditSnapshot, auditChanges, auditRow } from "./audit";
import { type Currency, estimate, HOME_CURRENCY } from "./currency";
import { ApiError, validationError } from "./errors";
import { rateFor } from "./fx-rate";
import { fxCostBusy, type FxValue, isValued, planRevaluation } from "./fx-cost";
import { allowedMethods, fitMethod, methodRule, PAYMENT_METHOD_LABELS, type PaymentMethod } from "./payment";
import { assertBalanced, expensePostings, incomePostings, type Posting, transferPostings } from "./postings";
import { afterGuardFailure, FX_RETRIES, guardVersion, isGuardFailure } from "./ledger-write";
import { addToMonthlySummary, removeFromMonthlySummary } from "./summary";
import { assertTagsExist } from "./tags";
import { CASH_COUNT_KIND, type CategoryKind, type Kind, type Source } from "./transaction-kinds";
import {
  type CategorizedTransaction, type EntryTransaction, type ExchangeSide, type ForeignAmount, getTransaction, requireTransaction,
  type Transaction, type TransferTransaction, VersionConflict,
} from "./transaction-read";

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

export const TRANSFER_HAS_NO_CATEGORY = "轉帳沒有小類、付款帳戶、付款方式和實際台幣金額，請改用轉出和轉入帳戶";
export const CATEGORIZED_HAS_NO_TRANSFER = "支出和收入沒有轉出、轉入帳戶和換到的金額";
export const TRANSFER_HAS_NO_CURRENCY = "轉帳沒有幣別，金額的幣別就是轉出和轉入帳戶的幣別";

/** 寫入一筆交易需要的完整欄位（新增時的請求、修改時合併後的結果）。 */
type Fields = Omit<NewCategorized, "id" | "source"> | Omit<NewTransfer, "id" | "source">;

/** 稽核紀錄比對的欄位。標籤依 id 排序，換順序不算修改。 */
function snapshot(fields: AuditSnapshot & { tagIds: number[] }): AuditSnapshot {
  return { ...fields, tagIds: [...fields.tagIds].sort((a, b) => a - b) };
}

/** 支出和收入的稽核欄位：電子支付付外幣才有實際台幣金額，其他交易的舊紀錄才不會多出一個欄位。 */
function categorizedSnapshot(fields: Omit<NewCategorized, "id" | "source">): AuditSnapshot {
  const { homeAmount, ...rest } = fields;
  return snapshot(homeAmount === null ? rest : { ...rest, homeAmount });
}

/** 轉帳的稽核欄位：兌換才有換到的金額，同幣別轉帳的舊紀錄才不會多出一個欄位。 */
function transferSnapshot(fields: Omit<NewTransfer, "id" | "source">): AuditSnapshot {
  const { toAmount, ...rest } = fields;
  return snapshot(toAmount === null ? rest : { ...rest, toAmount });
}

function snapshotOf(tx: EntryTransaction): AuditSnapshot {
  const common = { date: tx.date, item: tx.item, note: tx.note };
  const tagIds = tx.tags.map((t) => t.id);
  if (tx.kind === "transfer") {
    return transferSnapshot({
      kind: tx.kind,
      ...common,
      amount: transferAmount(tx),
      fromAccountId: tx.fromAccount.id,
      toAccountId: tx.toAccount.id,
      toAmount: tx.exchange?.to.amount ?? null,
      tagIds,
    });
  }
  return categorizedSnapshot({
    kind: tx.kind,
    ...common,
    categoryId: tx.category.id,
    amount: enteredAmount(tx),
    currency: tx.foreign?.currency ?? HOME_CURRENCY,
    paymentAccountId: tx.paymentAccount.id,
    paymentMethod: tx.paymentMethod,
    homeAmount: tx.homeAmount,
    tagIds,
  });
}

/** 轉帳輸入的金額：轉出帳戶的幣別，同幣別外幣帳戶之間是原幣金額，兌換是付出的金額。 */
const transferAmount = (tx: TransferTransaction) => tx.foreign?.amount ?? tx.exchange?.from.amount ?? tx.amount;

/** 使用者輸入的金額：外幣交易是原幣金額，台幣交易是台幣金額。 */
function enteredAmount(tx: CategorizedTransaction): number {
  if (tx.foreign) return tx.foreign.amount;
  if (tx.amount === null) throw new Error(`台幣交易 ${tx.id} 沒有金額`);
  return tx.amount;
}

/**
 * 要寫入的分錄：外幣交易的分錄另外記原幣金額和匯率，匯率是 null 時台幣金額先記 0，之後補算。
 * plug 是依換匯成本計算時吸收差額的那一個（小類或匯兌損益），金額由外幣帳戶那邊決定。
 */
type WritePosting = Posting & { foreign: ForeignAmount | null; isEstimate: boolean; plug?: boolean };

const insertPostings = (db: D1Database, id: string, postings: WritePosting[]) =>
  postings.map((p) =>
    db
      .prepare(
        `INSERT INTO postings (tx_id, account_id, amount, orig_currency, orig_amount, fx_rate, is_estimate)
         VALUES (?, ?, ?, ?, ?, ?, ?)`,
      )
      .bind(
        id,
        p.accountId,
        p.amount,
        p.foreign?.currency ?? null,
        p.foreign?.amount ?? null,
        p.foreign?.rate ?? null,
        p.isEstimate ? 1 : 0,
      ),
  );

const homePostings = (postings: Posting[]): WritePosting[] => postings.map((p) => ({ ...p, foreign: null, isEstimate: false }));

const foreignNotAllowed = (message: string) => new ApiError(400, "FOREIGN_CURRENCY_NOT_ALLOWED", message);

/**
 * 支出和收入的台幣金額怎麼來：台幣交易就是輸入的金額；從台幣銀行帳戶付或收外幣，依交易日匯率估算
 * （GLOSSARY「估算金額」），用電子支付付款時改成照實記（paidPostings）；記在外幣帳戶上，幣別固定是帳戶的幣別，
 * 依換匯成本計算。台幣現金帳戶只能記台幣。
 */
async function currencyMode(
  db: D1Database,
  kind: CategoryKind,
  accountId: number,
  currency: Currency,
): Promise<"home" | "estimate" | "fxCost"> {
  const account = await findPaymentAccount(db, accountId, true);
  if (!account) throw new ApiError(400, "INVALID_PAYMENT_ACCOUNT", "必須選擇一個沒有封存的付款帳戶");
  if (account.currency !== HOME_CURRENCY) {
    if (currency !== account.currency) {
      throw new ApiError(
        400,
        "CURRENCY_LOCKED",
        `付款帳戶是${account.name}，幣別固定為 ${account.currency}`,
      );
    }
    return "fxCost";
  }
  if (currency === HOME_CURRENCY) return "home";
  if (account.isCash) {
    throw foreignNotAllowed(
      kind === "income"
        ? "台幣現金帳戶只能記台幣，外幣收入請存進外幣帳戶或台幣銀行帳戶"
        : "外幣只能從台幣銀行帳戶刷卡、轉帳或電子支付，或用外幣帳戶付",
    );
  }
  return "estimate";
}

/** 台幣銀行帳戶上外幣支出、收入的分錄：原幣金額依交易日匯率換算成台幣；抓不到匯率時台幣金額先記 0。 */
async function foreignPostings(db: D1Database, postings: Posting[], currency: Currency, date: string): Promise<WritePosting[]> {
  const rate = await rateFor(db, currency, date);
  return postings.map((p) => ({
    accountId: p.accountId,
    amount: rate === null ? 0 : estimate(p.amount, rate),
    foreign: { currency, amount: p.amount, rate },
    isEstimate: true,
  }));
}

/**
 * 從台幣銀行帳戶用電子支付付外幣的分錄：照 App 顯示的實際台幣金額記，匯率 = 台幣 ÷ 原幣，不是估算。
 * 只有小類那邊記原幣金額，台幣帳戶扣的就是台幣。
 */
function paidPostings(categoryId: number, accountId: number, foreign: ExchangeSide, homeAmount: number): WritePosting[] {
  const [category, account] = expensePostings(categoryId, accountId, homeAmount);
  return [
    { ...category, foreign: { ...foreign, rate: homeAmount / foreign.amount }, isEstimate: false },
    { ...account, foreign: null, isEstimate: false },
  ];
}

/** 系統小類「匯兌損益」：外幣換回台幣時，實收台幣和換匯成本的差額記在這裡。 */
async function fxGainLossCategory(db: D1Database): Promise<number> {
  const row = await db
    .prepare("SELECT id FROM accounts WHERE type = 'expense' AND is_system = 1 AND name = '匯兌損益'")
    .first<{ id: number }>();
  if (!row) throw new Error("沒有「匯兌損益」系統小類");
  return row.id;
}

/**
 * 兌換的分錄（GLOSSARY「兌換」）。台幣換外幣：台幣帳戶 −實付台幣，外幣帳戶 +同樣的台幣金額，
 * 原幣金額記換到的外幣。外幣換回台幣：台幣帳戶 +實收台幣，外幣帳戶依換匯成本扣（由重算填入），
 * 兩者的差額記在「匯兌損益」，所以把外幣全部換回時，外幣帳戶的原幣餘額和台幣成本一起歸零。
 */
async function exchangePostings(
  db: D1Database,
  from: { id: number; currency: Currency },
  to: { id: number; currency: Currency },
  amount: number,
  toAmount: number,
): Promise<WritePosting[]> {
  if (from.currency === HOME_CURRENCY) {
    return [
      { accountId: to.id, amount, foreign: { currency: to.currency, amount: toAmount, rate: amount / toAmount }, isEstimate: false },
      { accountId: from.id, amount: -amount, foreign: null, isEstimate: false },
    ];
  }
  return [
    { accountId: to.id, amount: toAmount, foreign: null, isEstimate: false },
    { accountId: from.id, amount: 0, foreign: { currency: from.currency, amount: -amount, rate: null }, isEstimate: false },
    { accountId: await fxGainLossCategory(db), amount: -toAmount, foreign: null, isEstimate: false, plug: true },
  ];
}

const insertTags = (db: D1Database, id: string, tagIds: number[]) =>
  tagIds.map((tagId) => db.prepare("INSERT INTO transaction_tags (tx_id, tag_id) VALUES (?, ?)").bind(id, tagId));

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
 * 轉帳的兩個帳戶：不同、都是沒有封存的付款帳戶。幣別不同時是兌換，其中一邊必須是台幣；
 * 同幣別的外幣帳戶之間可以轉帳（共用一個換匯成本），不同外幣之間不能直接轉帳或兌換。
 */
async function transferAccounts(
  db: D1Database,
  fromId: number,
  toId: number,
  original: Original,
): Promise<{ from: { id: number; currency: Currency }; to: { id: number; currency: Currency } }> {
  if (fromId === toId) throw new ApiError(400, "SAME_ACCOUNT", "轉出和轉入不能是同一個帳戶");
  const [from, to] = await Promise.all([usableAccount(db, fromId, original), usableAccount(db, toId, original)]);
  if (!from || !to) throw new ApiError(400, "INVALID_PAYMENT_ACCOUNT", "轉出和轉入都必須是沒有封存的付款帳戶");
  if (from.currency !== HOME_CURRENCY && to.currency !== HOME_CURRENCY && from.currency !== to.currency) {
    throw new ApiError(
      400,
      "CURRENCY_MISMATCH",
      `轉出帳戶是 ${from.currency}、轉入帳戶是 ${to.currency}，不同外幣之間不能直接轉帳或兌換，請經過台幣帳戶`,
    );
  }
  return { from: { id: from.id, currency: from.currency as Currency }, to: { id: to.id, currency: to.currency as Currency } };
}

/**
 * 決定交易記在哪個付款帳戶、用什麼付款方式，並檢查兩者的組合。
 * 沒帶付款方式時用原本的付款方式，不合帳戶的規則時改用帳戶允許的第一個。
 */
async function resolvePayment(
  db: D1Database,
  input: Pick<NewCategorized, "kind" | "paymentAccountId" | "paymentMethod">,
  original: Original,
): Promise<{ accountId: number; method: PaymentMethod | null }> {
  let account: { id: number; isCash: boolean } | null;
  let fallback: PaymentMethod | null = original.method;
  if (input.paymentAccountId === null) {
    const d = await defaultPayment(db, input.kind);
    account = { id: d.accountId, isCash: d.isCash };
    fallback = d.method;
  } else {
    account = await usableAccount(db, input.paymentAccountId, original);
    if (!account) throw new ApiError(400, "INVALID_PAYMENT_ACCOUNT", "必須選擇一個沒有封存的付款帳戶");
  }
  if (input.kind === "income") return { accountId: account.id, method: null };

  const method = input.paymentMethod ?? fitMethod(account.isCash, fallback);
  if (!allowedMethods(account.isCash).includes(method)) {
    throw new ApiError(400, "INVALID_PAYMENT_METHOD", `${methodRule(account.isCash)}，不能用${PAYMENT_METHOD_LABELS[method]}`);
  }
  return { accountId: account.id, method };
}

/** 寫入一筆交易的時候：交易的 id 和建立時間決定它在換匯成本重算裡的順序。 */
type WriteContext = { txId: string; createdAt: string; source: Source; now: string; original: Original };

type Write = {
  postings: WritePosting[];
  method: PaymentMethod | null;
  after: AuditSnapshot;
  /** 換匯成本重算的 guard，放在 batch 最前面。 */
  guards: D1PreparedStatement[];
  /** 外幣帳戶裡其他交易的重算。 */
  revaluations: D1PreparedStatement[];
};

/**
 * 把依換匯成本算出的金額填進外幣帳戶那邊的分錄，吸收差額的分錄跟著改，分錄加總仍為 0。
 * 同幣別外幣帳戶之間的轉帳（sides 有兩邊）沒有吸收差額的分錄：轉入那邊 +台幣、轉出那邊 −同樣的台幣。
 */
function applyValue(postings: WritePosting[], sides: WritePosting[], value: FxValue): void {
  if (sides.length > 1) {
    for (const p of sides) {
      p.amount = Math.sign(p.foreign?.amount ?? 0) * value.amount;
      p.isEstimate = value.isEstimate;
      if (p.foreign) p.foreign.rate = value.rate;
    }
    return;
  }
  const [account] = sides;
  account.amount = value.amount;
  account.isEstimate = value.isEstimate;
  if (account.foreign) account.foreign.rate = value.rate;
  const plug = postings.find((p) => p.plug);
  if (!plug) throw new Error("依換匯成本計算的交易沒有吸收差額的分錄");
  plug.amount = -postings.filter((p) => p !== plug).reduce((s, p) => s + p.amount, 0);
  if (plug.foreign) {
    plug.foreign.rate = value.rate;
    plug.isEstimate = value.isEstimate;
  }
}

/**
 * 交易新增、修改或刪除時，它記到或原本記在的外幣帳戶，每個幣別都重算換匯成本（fx-cost.ts）。
 * 這筆交易本身依換匯成本計算時，算出的金額直接填進 postings。
 */
export async function revalueAccounts(
  db: D1Database,
  kind: Kind | null,
  date: string,
  postings: WritePosting[],
  ctx: WriteContext,
): Promise<Pick<Write, "guards" | "revaluations">> {
  const guards: D1PreparedStatement[] = [];
  const revaluations: D1PreparedStatement[] = [];
  const pools = new Map<Currency, number[]>();
  for (const id of new Set([...postings.map((p) => p.accountId), ...ctx.original.accountIds])) {
    const account = await findPaymentAccount(db, id, true);
    if (!account || account.currency === HOME_CURRENCY) continue;
    const currency = account.currency as Currency;
    pools.set(currency, [...(pools.get(currency) ?? []), id]);
  }
  for (const [currency, ids] of pools) {
    const sides = postings.filter((p) => ids.includes(p.accountId));
    const legs = sides.map((p) => {
      const orig = p.foreign?.amount ?? 0;
      const valued = kind !== null && isValued(kind, orig);
      return { txId: ctx.txId, accountId: p.accountId, date, createdAt: ctx.createdAt, opening: false, orig, fixed: valued ? null : p.amount };
    });
    const plan = await planRevaluation(db, currency, { txId: ctx.txId, legs }, ctx.source, ctx.now);
    guards.push(plan.guard);
    revaluations.push(...plan.statements);
    if (sides.length > 0 && plan.own) applyValue(postings, sides, plan.own);
  }
  return { guards, revaluations };
}

/** 檢查欄位並算出要寫入的分錄、付款方式、稽核紀錄的欄位，以及外幣帳戶的重算。 */
async function prepareWrite(db: D1Database, fields: Fields, ctx: WriteContext): Promise<Write> {
  await assertTagsExist(db, fields.tagIds);
  const integer = (v: number) => {
    if (!Number.isSafeInteger(v)) throw validationError("台幣金額必須是整數");
  };
  let postings: WritePosting[];
  let method: PaymentMethod | null = null;
  let after: AuditSnapshot;
  if (fields.kind === "transfer") {
    const { from, to } = await transferAccounts(db, fields.fromAccountId, fields.toAccountId, ctx.original);
    if (from.currency === HOME_CURRENCY) integer(fields.amount);
    if (from.currency === to.currency) {
      if (fields.toAmount !== null) throw validationError("幣別相同的轉帳沒有換到的金額");
      const moved = transferPostings(fields.fromAccountId, fields.toAccountId, fields.amount);
      postings =
        from.currency === HOME_CURRENCY
          ? homePostings(moved)
          : // 同幣別外幣帳戶之間：金額是原幣，台幣金額由換匯成本重算填入，不是兌換，沒有匯兌損益。
            moved.map((p) => ({
              accountId: p.accountId,
              amount: 0,
              foreign: { currency: from.currency, amount: p.amount, rate: null },
              isEstimate: false,
            }));
    } else {
      if (fields.toAmount === null) {
        throw validationError(`轉出帳戶是 ${from.currency}、轉入帳戶是 ${to.currency}，兌換要帶換到的金額`);
      }
      if (to.currency === HOME_CURRENCY) integer(fields.toAmount);
      postings = await exchangePostings(db, from, to, fields.amount, fields.toAmount);
    }
    after = transferSnapshot(fields);
  } else {
    if (fields.currency === HOME_CURRENCY) integer(fields.amount);
    await assertCategory(db, fields.kind, fields.categoryId, ctx.original);
    const payment = await resolvePayment(db, fields, ctx.original);
    method = payment.method;
    const entered = (fields.kind === "income" ? incomePostings : expensePostings)(fields.categoryId, payment.accountId, fields.amount);
    const mode = await currencyMode(db, fields.kind, payment.accountId, fields.currency);
    const paid = mode === "estimate" && method === "epay";
    if (paid !== (fields.homeAmount !== null)) {
      throw validationError(
        paid ? "用電子支付付外幣時要帶 App 顯示的實際台幣金額" : "只有從台幣銀行帳戶用電子支付付外幣時才帶實際台幣金額",
      );
    }
    if (paid && fields.homeAmount !== null) {
      postings = paidPostings(fields.categoryId, payment.accountId, { currency: fields.currency, amount: fields.amount }, fields.homeAmount);
    } else if (mode === "home") postings = homePostings(entered);
    else if (mode === "estimate") postings = await foreignPostings(db, entered, fields.currency, fields.date);
    else {
      // 台幣金額由換匯成本重算填入；小類那邊吸收差額。
      postings = entered.map((p) => ({
        accountId: p.accountId,
        amount: 0,
        foreign: { currency: fields.currency, amount: p.amount, rate: null },
        isEstimate: false,
        plug: p.accountId === fields.categoryId,
      }));
    }
    after = categorizedSnapshot({ ...fields, paymentAccountId: payment.accountId, paymentMethod: method });
  }
  const fx = await revalueAccounts(db, fields.kind, fields.date, postings, ctx);
  assertBalanced(postings);
  return { postings, method, after, ...fx };
}

/** 修改後的完整欄位：沒帶的欄位維持原本的值。轉帳和支出、收入之間不能互換。 */
function patchedFields(current: EntryTransaction, patch: TransactionPatch): Fields {
  const kind = patch.kind ?? current.kind;
  const kindChanged = () => validationError("轉帳不能改成支出或收入，支出和收入也不能改成轉帳");
  const common = {
    date: patch.date ?? current.date,
    item: patch.item ?? current.item,
    note: patch.note !== undefined ? patch.note : current.note,
    tagIds: patch.tagIds ?? current.tags.map((t) => t.id),
  };
  if (current.kind === "transfer") {
    if (kind !== "transfer") throw kindChanged();
    if (
      patch.categoryId !== undefined || patch.paymentAccountId !== undefined || patch.paymentMethod !== undefined ||
      patch.homeAmount !== undefined
    ) {
      throw validationError(TRANSFER_HAS_NO_CATEGORY);
    }
    if (patch.currency !== undefined) throw validationError(TRANSFER_HAS_NO_CURRENCY);
    const fromAccountId = patch.fromAccountId ?? current.fromAccount.id;
    const toAccountId = patch.toAccountId ?? current.toAccount.id;
    // 換了帳戶時，原本換到的金額可能是另一個幣別的數字，不沿用。
    const sameAccounts = fromAccountId === current.fromAccount.id && toAccountId === current.toAccount.id;
    return {
      kind: "transfer",
      ...common,
      amount: patch.amount ?? transferAmount(current),
      fromAccountId,
      toAccountId,
      toAmount: patch.toAmount !== undefined ? patch.toAmount : sameAccounts ? (current.exchange?.to.amount ?? null) : null,
    };
  }
  if (kind === "transfer") throw kindChanged();
  if (patch.fromAccountId !== undefined || patch.toAccountId !== undefined || patch.toAmount !== undefined) {
    throw validationError(CATEGORIZED_HAS_NO_TRANSFER);
  }
  if (kind === "income" && patch.paymentMethod != null) throw validationError("收入沒有付款方式");
  const currency = patch.currency ?? current.foreign?.currency ?? HOME_CURRENCY;
  // 原本的金額是另一個幣別的數字，換幣別時沿用會把日圓 180 當成台幣 180。
  if (currency !== (current.foreign?.currency ?? HOME_CURRENCY) && patch.amount === undefined) {
    throw validationError("換幣別時要一起帶金額");
  }
  const paymentAccountId = patch.paymentAccountId ?? current.paymentAccount.id;
  // 電子支付付外幣的實際台幣金額：幣別、付款帳戶和付款方式都沒換時沿用，換了就要重新帶。
  const keepsPaid =
    currency === current.foreign?.currency &&
    paymentAccountId === current.paymentAccount.id &&
    (patch.paymentMethod ?? current.paymentMethod) === "epay";
  return {
    kind,
    ...common,
    // 外幣交易沒帶金額時沿用原幣金額。
    amount: patch.amount ?? enteredAmount(current),
    currency,
    categoryId: patch.categoryId ?? current.category.id,
    paymentAccountId,
    paymentMethod: patch.paymentMethod ?? null,
    homeAmount: patch.homeAmount !== undefined ? patch.homeAmount : keepsPaid ? current.homeAmount : null,
  };
}

const isDuplicateId = (err: unknown) =>
  err instanceof Error && err.message.includes("UNIQUE constraint failed: transactions.id");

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
  for (let attempt = 1; ; attempt++) {
    const now = new Date().toISOString();
    const ctx = { txId: input.id, createdAt: now, source: input.source, now, original: NEW_TRANSACTION };
    const { postings, method, after, guards, revaluations } = await prepareWrite(db, fields, ctx);
    try {
      await db.batch([
        ...guards,
        db
          .prepare(
            `INSERT INTO transactions (id, kind, date, item, note, payment_method, source, created_at, updated_at)
             VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
          )
          .bind(input.id, input.kind, input.date, input.item, input.note, method, input.source, now, now),
        ...insertPostings(db, input.id, postings),
        ...insertTags(db, input.id, input.tagIds),
        ...addToMonthlySummary(db, input.date, postings),
        ...auditChanges(db, input.id, null, after, "新增", input.source, now),
        ...revaluations,
      ]);
      break;
    } catch (err) {
      // 兩個重送同時抵達時，後到的那個撞上主鍵，改回傳先寫入的那一筆。
      const raced = isDuplicateId(err) ? await getTransaction(db, input.id) : null;
      if (raced) return { transaction: raced, created: false };
      if (!isGuardFailure(err)) throw err;
      if (attempt >= FX_RETRIES) throw fxCostBusy();
    }
  }

  const transaction = await getTransaction(db, input.id);
  if (!transaction) throw new Error(`剛寫入的交易 ${input.id} 讀不到`);
  return { transaction, created: true };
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
  for (let attempt = 1; ; attempt++) {
    const current = await requireTransaction(db, id);
    if (current.kind === CASH_COUNT_KIND) {
      throw new ApiError(400, "NOT_EDITABLE", "現金盤點要改錢包的實際金額，差額由系統重算");
    }
    if (current.version !== patch.version) throw new VersionConflict(current);

    const next = patchedFields(current, patch);
    const now = new Date().toISOString();
    const ctx = { txId: id, createdAt: current.createdAt, source: patch.source, now, original: originalOf(current) };
    const { postings, method, after, guards, revaluations } = await prepareWrite(db, next, ctx);

    try {
      await db.batch([
        guardVersion(db, id, patch.version),
        ...guards,
        removeFromMonthlySummary(db, current.date, id),
        db
          .prepare(
            `UPDATE transactions
             SET kind = ?, date = ?, item = ?, note = ?, payment_method = ?, version = version + 1, updated_at = ?
             WHERE id = ? AND version = ?`,
          )
          .bind(next.kind, next.date, next.item, next.note, method, now, id, patch.version),
        db.prepare("DELETE FROM postings WHERE tx_id = ?").bind(id),
        ...insertPostings(db, id, postings),
        db.prepare("DELETE FROM transaction_tags WHERE tx_id = ?").bind(id),
        ...insertTags(db, id, next.tagIds),
        ...addToMonthlySummary(db, next.date, postings),
        ...auditChanges(db, id, snapshotOf(current), after, "修改", patch.source, now),
        ...revaluations,
      ]);
      return requireTransaction(db, id);
    } catch (err) {
      const failure = await afterGuardFailure(db, id, patch.version, err, attempt);
      if (failure) throw failure;
    }
  }
}

/** 軟刪除：交易和分錄留著，月份彙總扣掉它的分錄，外幣帳戶裡之後的付款重算。回傳刪除後的版本。 */
export async function deleteTransaction(
  db: D1Database,
  id: string,
  { version, source }: { version: number; source: Source },
): Promise<Transaction> {
  for (let attempt = 1; ; attempt++) {
    const current = await requireTransaction(db, id);
    if (current.version !== version) throw new VersionConflict(current);
    const now = new Date().toISOString();
    const ctx = { txId: id, createdAt: current.createdAt, source, now, original: originalOf(current) };
    const { guards, revaluations } = await revalueAccounts(db, null, current.date, [], ctx);

    try {
      await db.batch([
        guardVersion(db, id, version),
        ...guards,
        removeFromMonthlySummary(db, current.date, id),
        db
          .prepare("UPDATE transactions SET deleted_at = ?1, version = version + 1, updated_at = ?1 WHERE id = ?2 AND version = ?3")
          .bind(now, id, version),
        auditRow(db, id, "deletedAt", null, JSON.stringify(now), "刪除", source, now),
        ...revaluations,
      ]);
      return { ...current, version: version + 1, updatedAt: now };
    } catch (err) {
      const failure = await afterGuardFailure(db, id, version, err, attempt);
      if (failure) throw failure;
    }
  }
}

