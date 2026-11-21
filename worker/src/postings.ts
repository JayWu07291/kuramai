import type { AuditSnapshot } from "./audit";
import { type Currency, estimate, HOME_CURRENCY } from "./currency";
import type { CategorizedMode, TransferMode } from "./entry-rules";
import { ApiError } from "./errors";
import type { FxValue } from "./fx-cost";
import type { PaymentMethod } from "./payment";
import { CASH_COUNT_KIND, type CategoryKind, OPENING_BALANCE_KIND } from "./transaction-kinds";

export type Posting = { accountId: number; amount: number };

export type ForeignAmount = { currency: Currency; amount: number; rate: number | null };

export type ExchangeSide = { currency: Currency; amount: number };

export type LedgerPosting = Posting & { foreign: ForeignAmount | null; isEstimate: boolean };

export type AccountType = "asset" | "income" | "expense" | "equity";

export type StoredPosting = LedgerPosting & { accountType: AccountType; accountCurrency: string };

export type PostingRow = {
  account_id: number;
  amount: number;
  orig_currency: string | null;
  orig_amount: number | null;
  fx_rate: number | null;
  is_estimate: number;
  account_type: string;
  account_currency: string;
};

export const storedPosting = (row: PostingRow): StoredPosting => ({
  accountId: row.account_id,
  amount: row.amount,
  foreign: row.orig_currency === null ? null : { currency: row.orig_currency as Currency, amount: row.orig_amount ?? 0, rate: row.fx_rate },
  isEstimate: row.is_estimate === 1,
  accountType: row.account_type as AccountType,
  accountCurrency: row.account_currency,
});

export type Role = { name: "category" | "account" | "from" | "to" | "fxGainLoss" | "equity"; fxLeg: boolean; plug: boolean };

export type Encoded = { postings: LedgerPosting[]; roles: Role[] };

export type AccountRef = { id: number; currency: string };

export type EntryFields =
  | {
      kind: CategoryKind;
      mode: CategorizedMode;
      categoryId: number;
      account: AccountRef;
      amount: number;
      currency: Currency;
      homeAmount: number | null;
    }
  | { kind: "transfer"; mode: TransferMode; from: AccountRef; to: AccountRef; amount: number; toAmount: number | null }
  | { kind: typeof CASH_COUNT_KIND; categoryId: number; account: AccountRef; difference: number }
  | { kind: typeof OPENING_BALANCE_KIND; account: AccountRef; equityId: number; amount: number; origAmount: number | null };

export type Lookups = { rate?: number | null; fxGainLossId?: number };

export type DecodeHeader = { kind: string; paymentMethod: PaymentMethod | null; actualAmount: number | null };

export type DecodedFields =
  | {
      kind: CategoryKind;
      categoryId: number;
      paymentAccountId: number;
      paymentMethod: PaymentMethod | null;
      amount: number;
      currency: Currency;
      homeAmount: number | null;
      home: number | null;
      isEstimate: boolean;
      foreign: ForeignAmount | null;
    }
  | {
      kind: "transfer";
      fromAccountId: number;
      toAccountId: number;
      amount: number;
      toAmount: number | null;
      home: number;
      exchange: { from: ExchangeSide; to: ExchangeSide; rate: number } | null;
      foreign: ForeignAmount | null;
      fxGainLoss: { categoryId: number; amount: number } | null;
    }
  | {
      kind: typeof CASH_COUNT_KIND;
      categoryId: number;
      accountId: number;
      actualAmount: number;
      difference: number;
      home: number | null;
      isEstimate: boolean;
      foreign: ForeignAmount | null;
    }
  | { kind: typeof OPENING_BALANCE_KIND; accountId: number; amount: number; origAmount: number | null };

const role = (name: Role["name"], fxLeg = false, plug = false): Role => ({ name, fxLeg, plug });

const isForeign = (account: AccountRef) => account.currency !== HOME_CURRENCY;

const home = (p: Posting): LedgerPosting => ({ ...p, foreign: null, isEstimate: false });

const atFxCost = (p: Posting, currency: Currency): LedgerPosting => ({
  accountId: p.accountId,
  amount: 0,
  foreign: { currency, amount: p.amount, rate: null },
  isEstimate: false,
});

function expensePostings(categoryId: number, paymentAccountId: number, amount: number): Posting[] {
  return [
    { accountId: categoryId, amount },
    { accountId: paymentAccountId, amount: -amount },
  ];
}

function incomePostings(categoryId: number, paymentAccountId: number, amount: number): Posting[] {
  return [
    { accountId: paymentAccountId, amount },
    { accountId: categoryId, amount: -amount },
  ];
}

function transferPostings(fromAccountId: number, toAccountId: number, amount: number): Posting[] {
  return [
    { accountId: toAccountId, amount },
    { accountId: fromAccountId, amount: -amount },
  ];
}

function encodeCategorized(fields: Extract<EntryFields, { kind: CategoryKind }>, lookups: Lookups): Encoded {
  const { kind, mode, categoryId, account, amount, currency } = fields;
  const entered = (kind === "income" ? incomePostings : expensePostings)(categoryId, account.id, amount);
  const fxLeg = isForeign(account);
  const roles = entered.map((p) => (p.accountId === categoryId ? role("category", false, fxLeg) : role("account", fxLeg)));
  if (mode === "paid") {
    if (fields.homeAmount === null) throw new Error("電子支付照實記要帶實際台幣金額");
    const homeAmount = fields.homeAmount;
    const [category, paid] = expensePostings(categoryId, account.id, homeAmount);
    return {
      postings: [
        { ...category, foreign: { currency, amount, rate: homeAmount / amount }, isEstimate: false },
        home(paid),
      ],
      roles: [role("category"), role("account")],
    };
  }
  if (mode === "estimate") {
    const rate = lookups.rate;
    if (rate === undefined) throw new Error("估算金額要先查好交易日的匯率");
    const postings = entered.map((p) => ({
      accountId: p.accountId,
      amount: rate === null ? 0 : estimate(p.amount, rate),
      foreign: { currency, amount: p.amount, rate },
      isEstimate: true,
    }));
    return { postings, roles };
  }
  return { postings: entered.map((p) => (mode === "fxCost" ? atFxCost(p, currency) : home(p))), roles };
}

function encodeTransfer(fields: Extract<EntryFields, { kind: "transfer" }>, lookups: Lookups): Encoded {
  const { mode, from, to, amount, toAmount } = fields;
  if (mode !== "exchange") {
    const moved = transferPostings(from.id, to.id, amount);
    const fxLeg = mode === "moved";
    return {
      postings: moved.map((p) => (fxLeg ? atFxCost(p, from.currency as Currency) : home(p))),
      roles: [role("to", fxLeg), role("from", fxLeg)],
    };
  }
  if (toAmount === null) throw new Error("兌換要帶換到的金額");
  if (!isForeign(from)) {
    return {
      postings: [
        { accountId: to.id, amount, foreign: { currency: to.currency as Currency, amount: toAmount, rate: amount / toAmount }, isEstimate: false },
        home({ accountId: from.id, amount: -amount }),
      ],
      roles: [role("to", true), role("from", false, true)],
    };
  }
  if (lookups.fxGainLossId === undefined) throw new Error("外幣換回台幣要先查好「匯兌損益」系統小類");
  return {
    postings: [
      home({ accountId: to.id, amount: toAmount }),
      { accountId: from.id, amount: 0, foreign: { currency: from.currency as Currency, amount: -amount, rate: null }, isEstimate: false },
      home({ accountId: lookups.fxGainLossId, amount: -toAmount }),
    ],
    roles: [role("to"), role("from", true), role("fxGainLoss", false, true)],
  };
}

function encodeCashCount(fields: Extract<EntryFields, { kind: typeof CASH_COUNT_KIND }>): Encoded {
  const { categoryId, account, difference } = fields;
  const fxLeg = isForeign(account);
  const side = (p: Posting) => (fxLeg ? atFxCost(p, account.currency as Currency) : home(p));
  return {
    postings: [side({ accountId: categoryId, amount: difference }), side({ accountId: account.id, amount: -difference })],
    roles: [role("category", false, fxLeg), role("account", fxLeg)],
  };
}

function encodeOpening(fields: Extract<EntryFields, { kind: typeof OPENING_BALANCE_KIND }>): Encoded {
  const { account, equityId, amount, origAmount } = fields;
  const fxLeg = isForeign(account);
  const orig = origAmount ?? 0;
  return {
    postings: [
      {
        accountId: account.id,
        amount,
        foreign: fxLeg ? { currency: account.currency as Currency, amount: orig, rate: orig ? amount / orig : null } : null,
        isEstimate: false,
      },
      home({ accountId: equityId, amount: -amount }),
    ],
    roles: [role("account", fxLeg), role("equity", false, fxLeg)],
  };
}

export function encode(fields: EntryFields, lookups: Lookups = {}): Encoded {
  switch (fields.kind) {
    case "transfer":
      return encodeTransfer(fields, lookups);
    case CASH_COUNT_KIND:
      return encodeCashCount(fields);
    case OPENING_BALANCE_KIND:
      return encodeOpening(fields);
    default:
      return encodeCategorized(fields, lookups);
  }
}

const isFxLeg = (p: StoredPosting) => p.accountType === "asset" && p.accountCurrency !== HOME_CURRENCY;

function nameOf(kind: string, p: StoredPosting): Role["name"] {
  if (p.accountType === "asset") {
    if (kind !== "transfer") return "account";
    return (p.foreign?.amount ?? p.amount) > 0 ? "to" : "from";
  }
  if (kind === "transfer" && p.accountType === "expense") return "fxGainLoss";
  if (kind === OPENING_BALANCE_KIND && p.accountType === "equity") return "equity";
  const categoryType = kind === CASH_COUNT_KIND ? "expense" : kind;
  if (p.accountType === categoryType) return "category";
  throw new Error(`${kind} 交易不該有記在 ${p.accountType} 帳戶上的分錄`);
}

export function rolesOf(kind: string, postings: StoredPosting[]): Role[] {
  const roles = postings.map((p) => role(nameOf(kind, p), isFxLeg(p)));
  if (roles.filter((r) => r.fxLeg).length === 1) {
    const plug = postings.findIndex((p) => p.accountType !== "asset");
    const other = roles.findIndex((r) => !r.fxLeg);
    const at = plug >= 0 ? plug : other;
    if (at >= 0) roles[at] = { ...roles[at], plug: true };
  }
  return roles;
}

export function storedEntry(kind: string, rows: PostingRow[]): Encoded & { postings: StoredPosting[] } {
  const postings = rows.map(storedPosting);
  return { postings, roles: rolesOf(kind, postings) };
}

export function applyFxCost({ postings, roles }: Encoded, value: FxValue): LedgerPosting[] {
  const next = postings.map((p) => ({ ...p, foreign: p.foreign && { ...p.foreign } }));
  const priced = (p: LedgerPosting, amount: number): LedgerPosting => ({
    ...p,
    amount,
    isEstimate: value.isEstimate,
    foreign: p.foreign && { ...p.foreign, rate: value.rate },
  });
  const legs = roles.flatMap((r, i) => (r.fxLeg ? [i] : []));
  if (legs.length === 0) return next;
  if (legs.length > 1) {
    for (const i of legs) next[i] = priced(next[i], Math.sign(next[i].foreign?.amount ?? 0) * Math.abs(value.amount));
    return next;
  }
  const [leg] = legs;
  next[leg] = priced(next[leg], value.amount);
  const plug = roles.findIndex((r) => r.plug);
  if (plug < 0) throw new Error("依換匯成本計算的交易沒有吸收差額的分錄");
  const rest = next.reduce((s, p, i) => (i === plug ? s : s + p.amount), 0);
  next[plug] = next[plug].foreign ? priced(next[plug], 0 - rest) : { ...next[plug], amount: 0 - rest };
  return next;
}

const postingOf = ({ postings, roles }: Encoded, name: Role["name"]): LedgerPosting | undefined =>
  postings[roles.findIndex((r) => r.name === name)];

function decodeTransfer(entry: Encoded): DecodedFields {
  const find = (name: Role["name"]) => postingOf(entry, name);
  const to = find("to");
  const from = find("from");
  if (!to || !from) throw new Error("轉帳的分錄不完整");
  if (from.foreign && to.foreign) {
    const amount = Math.abs(to.foreign.amount);
    return {
      kind: "transfer",
      fromAccountId: from.accountId,
      toAccountId: to.accountId,
      amount,
      toAmount: null,
      home: Math.abs(to.amount),
      exchange: null,
      foreign: { currency: to.foreign.currency, amount, rate: to.foreign.rate },
      fxGainLoss: null,
    };
  }
  const foreignSide = from.foreign ? from : to.foreign ? to : null;
  const homeSide = foreignSide === from ? to : from;
  const side = (p: LedgerPosting): ExchangeSide => ({
    currency: p.foreign?.currency ?? HOME_CURRENCY,
    amount: Math.abs(p.foreign?.amount ?? p.amount),
  });
  const exchange = foreignSide && {
    from: side(from),
    to: side(to),
    rate: Math.abs(homeSide.amount) / Math.abs(foreignSide.foreign?.amount ?? 1),
  };
  const gainLoss = find("fxGainLoss");
  return {
    kind: "transfer",
    fromAccountId: from.accountId,
    toAccountId: to.accountId,
    amount: exchange?.from.amount ?? Math.abs(homeSide.amount),
    toAmount: exchange?.to.amount ?? null,
    home: Math.abs(homeSide.amount),
    exchange,
    foreign: null,
    fxGainLoss: gainLoss && from.foreign?.rate != null ? { categoryId: gainLoss.accountId, amount: gainLoss.amount } : null,
  };
}

export function decode(header: DecodeHeader, entry: Encoded): DecodedFields {
  const { kind } = header;
  if (kind === "transfer") return decodeTransfer(entry);
  const find = (name: Role["name"]) => postingOf(entry, name);
  const account = find("account");
  if (!account) throw new Error(`${kind} 交易沒有付款帳戶的分錄`);
  if (kind === OPENING_BALANCE_KIND) {
    return { kind, accountId: account.accountId, amount: account.amount, origAmount: account.foreign?.amount ?? null };
  }
  const category = find("category");
  if (!category) throw new Error(`${kind} 交易沒有小類的分錄`);
  const pending = category.foreign !== null && category.foreign.rate === null;
  if (kind === CASH_COUNT_KIND) {
    return {
      kind,
      categoryId: category.accountId,
      accountId: account.accountId,
      actualAmount: header.actualAmount ?? 0,
      difference: category.foreign?.amount ?? category.amount,
      home: pending ? null : category.amount,
      isEstimate: category.isEstimate,
      foreign: category.foreign && { ...category.foreign },
    };
  }
  if (kind !== "expense" && kind !== "income") throw new Error(`不認得的交易種類 ${kind}`);
  const foreign = category.foreign && { ...category.foreign, amount: Math.abs(category.foreign.amount) };
  const paid = header.paymentMethod === "epay" && foreign !== null && account.foreign === null;
  return {
    kind,
    categoryId: category.accountId,
    paymentAccountId: account.accountId,
    paymentMethod: header.paymentMethod,
    amount: foreign?.amount ?? Math.abs(category.amount),
    currency: foreign?.currency ?? HOME_CURRENCY,
    homeAmount: paid ? Math.abs(account.amount) : null,
    home: pending ? null : Math.abs(category.amount),
    isEstimate: category.isEstimate,
    foreign,
  };
}

export type SnapshotHeader = { date: string; item: string; note: string | null; tagIds?: number[] };

export function snapshotOf(header: SnapshotHeader, fields: DecodedFields): AuditSnapshot {
  const { date } = header;
  const common = { date, item: header.item, note: header.note, tagIds: [...(header.tagIds ?? [])].sort((a, b) => a - b) };
  switch (fields.kind) {
    case "transfer": {
      const { kind, amount, fromAccountId, toAccountId, toAmount } = fields;
      return { kind, ...common, amount, fromAccountId, toAccountId, ...(toAmount !== null && { toAmount }) };
    }
    case CASH_COUNT_KIND: {
      const { accountId, actualAmount, difference, foreign } = fields;
      const bookBalance = Math.round((actualAmount + difference) * 100) / 100;
      return { accountId, date, actualAmount, bookBalance, amount: difference, ...(foreign && { homeAmount: fields.home ?? 0 }) };
    }
    case OPENING_BALANCE_KIND: {
      const { accountId, amount, origAmount } = fields;
      return { accountId, date, amount, ...(origAmount !== null && { origAmount }) };
    }
    default: {
      const { kind, categoryId, amount, currency, paymentAccountId, paymentMethod, homeAmount } = fields;
      return {
        kind, ...common, categoryId, amount, currency, paymentAccountId, paymentMethod, ...(homeAmount !== null && { homeAmount }),
      };
    }
  }
}

export function assertBalanced(postings: Posting[]): void {
  if (postings.some((p) => !Number.isSafeInteger(p.amount))) {
    throw new ApiError(422, "UNBALANCED_POSTINGS", "分錄金額必須是整數");
  }
  const sum = postings.reduce((acc, p) => acc + p.amount, 0);
  if (sum !== 0) throw new ApiError(422, "UNBALANCED_POSTINGS", `分錄加總為 ${sum}，不是 0`);
}
