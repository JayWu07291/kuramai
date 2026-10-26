/**
 * 分錄 codec：一種交易的分錄長什麼樣、每筆分錄扮演什麼角色，只寫在這裡。
 * 編碼（欄位 → 分錄和角色）、角色（從 D1 讀回的分錄推出）、套用換匯成本、解碼（分錄 → 不含名稱的交易欄位）
 * 和稽核快照都是純函式，不碰 D1：匯率、系統小類的 id 由呼叫端先查好再傳進來。
 */
import type { AuditSnapshot } from "./audit";
import { type Currency, estimate, HOME_CURRENCY } from "./currency";
import type { CategorizedMode, TransferMode } from "./entry-rules";
import { ApiError } from "./errors";
import type { FxValue } from "./fx-cost";
import type { PaymentMethod } from "./payment";
import { CASH_COUNT_KIND, type CategoryKind, OPENING_BALANCE_KIND } from "./transaction-kinds";

export type Posting = { accountId: number; amount: number };

/**
 * 外幣交易的原幣金額和匯率；匯率是 null 表示還沒抓到，估算金額還沒算出來。
 * 從外幣帳戶付、不是估算的交易，rate 是換匯成本。
 */
export type ForeignAmount = { currency: Currency; amount: number; rate: number | null };

/** 兌換一邊的金額，幣別是那個帳戶的幣別。 */
export type ExchangeSide = { currency: Currency; amount: number };

/** 要寫入的分錄：外幣交易的分錄另外記原幣金額和匯率，匯率是 null 時台幣金額先記 0，之後補算。 */
export type LedgerPosting = Posting & { foreign: ForeignAmount | null; isEstimate: boolean };

export type AccountType = "asset" | "income" | "expense" | "equity";

/** 從 D1 讀回的分錄：加上帳戶的類型和幣別，推角色用。 */
export type StoredPosting = LedgerPosting & { accountType: AccountType; accountCurrency: string };

/** postings JOIN accounts 讀回的一列（欄位名稱照 SQL）。 */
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

/**
 * 分錄的角色。name：
 * - category：支出、收入的小類，現金盤點的「未記錄的現金支出」；
 * - account：支出、收入的付款帳戶，現金盤點的現金帳戶，期初餘額的付款帳戶；
 * - from、to：轉帳的轉出和轉入帳戶；
 * - fxGainLoss：外幣換回台幣時的「匯兌損益」；
 * - equity：期初餘額的另一邊。
 * fxLeg 是記在外幣帳戶上的分錄（外幣腳，同幣別外幣帳戶之間的轉帳兩邊都是），跟著換匯成本重算；
 * plug 是只有一個外幣腳時吸收差額的分錄，金額由外幣腳決定。
 */
export type Role = { name: "category" | "account" | "from" | "to" | "fxGainLoss" | "equity"; fxLeg: boolean; plug: boolean };

/** 一筆交易的分錄和角色，roles[i] 是 postings[i] 的角色。 */
export type Encoded = { postings: LedgerPosting[]; roles: Role[] };

/** 已經查好的付款帳戶。 */
export type AccountRef = { id: number; currency: string };

/** 編碼用的欄位。支出、收入和轉帳的 mode 來自記帳規則（entry-rules.ts）。 */
export type EntryFields =
  | {
      kind: CategoryKind;
      mode: CategorizedMode;
      categoryId: number;
      account: AccountRef;
      /** amount 的幣別；外幣時 amount 是原幣金額。 */
      amount: number;
      currency: Currency;
      /** 電子支付照實記（mode 是 paid）的台幣金額；其他交易是 null。 */
      homeAmount: number | null;
    }
  | { kind: "transfer"; mode: TransferMode; from: AccountRef; to: AccountRef; amount: number; toAmount: number | null }
  | { kind: typeof CASH_COUNT_KIND; categoryId: number; account: AccountRef; difference: number }
  | { kind: typeof OPENING_BALANCE_KIND; account: AccountRef; equityId: number; amount: number; origAmount: number | null };

/**
 * 呼叫端先查好的值，要查哪些由記帳規則的 mode 決定：estimate 要交易日的匯率（抓不到是 null），
 * 外幣換回台幣的兌換要「匯兌損益」系統小類的 id。
 */
export type Lookups = { rate?: number | null; fxGainLossId?: number };

/** 解碼要用到的交易表頭。 */
export type DecodeHeader = { kind: string; paymentMethod: PaymentMethod | null; actualAmount: number | null };

/**
 * 解碼後的交易欄位，不含名稱、圖示和標籤（transaction-read.ts 再補上）。
 * amount 是使用者輸入的金額（外幣交易是原幣）；home 是正的台幣金額，外幣那邊還沒抓到匯率時是 null。
 */
export type DecodedFields =
  | {
      kind: CategoryKind;
      categoryId: number;
      paymentAccountId: number;
      paymentMethod: PaymentMethod | null;
      amount: number;
      currency: Currency;
      /** 電子支付照實記的台幣金額；其他交易是 null。 */
      homeAmount: number | null;
      home: number | null;
      isEstimate: boolean;
      foreign: ForeignAmount | null;
    }
  | {
      kind: "transfer";
      fromAccountId: number;
      toAccountId: number;
      /** 轉出帳戶幣別的金額。 */
      amount: number;
      /** 兌換換到的金額；同幣別的轉帳是 null。 */
      toAmount: number | null;
      /** 台幣那一邊的金額；同幣別外幣帳戶之間是轉入那邊的台幣金額。 */
      home: number;
      exchange: { from: ExchangeSide; to: ExchangeSide; rate: number } | null;
      /** 同幣別外幣帳戶之間轉過去的原幣金額；其他轉帳是 null。 */
      foreign: ForeignAmount | null;
      /** 匯兌損益的台幣金額；外幣那邊的換匯成本還沒算出來或不是換回台幣時是 null。 */
      fxGainLoss: { categoryId: number; amount: number } | null;
    }
  | {
      kind: typeof CASH_COUNT_KIND;
      categoryId: number;
      accountId: number;
      actualAmount: number;
      /** 帳上餘額 − 實際金額，幣別是帳戶的幣別。 */
      difference: number;
      /** 記成「未記錄的現金支出」的台幣金額，有正有負。 */
      home: number | null;
      isEstimate: boolean;
      foreign: ForeignAmount | null;
    }
  | { kind: typeof OPENING_BALANCE_KIND; accountId: number; amount: number; origAmount: number | null };

const role = (name: Role["name"], fxLeg = false, plug = false): Role => ({ name, fxLeg, plug });

const isForeign = (account: AccountRef) => account.currency !== HOME_CURRENCY;

const home = (p: Posting): LedgerPosting => ({ ...p, foreign: null, isEstimate: false });

/** 依換匯成本計算的分錄：台幣金額先記 0，由換匯成本重算填入。 */
const atFxCost = (p: Posting, currency: Currency): LedgerPosting => ({
  accountId: p.accountId,
  amount: 0,
  foreign: { currency, amount: p.amount, rate: null },
  isEstimate: false,
});

/** 支出：小類 +金額、付款帳戶 −金額。 */
function expensePostings(categoryId: number, paymentAccountId: number, amount: number): Posting[] {
  return [
    { accountId: categoryId, amount },
    { accountId: paymentAccountId, amount: -amount },
  ];
}

/** 收入：付款帳戶 +金額、收入小類 −金額。 */
function incomePostings(categoryId: number, paymentAccountId: number, amount: number): Posting[] {
  return [
    { accountId: paymentAccountId, amount },
    { accountId: categoryId, amount: -amount },
  ];
}

/** 轉帳：轉入帳戶 +金額、轉出帳戶 −金額。兩邊都是付款帳戶，不碰支出和收入小類。 */
function transferPostings(fromAccountId: number, toAccountId: number, amount: number): Posting[] {
  return [
    { accountId: toAccountId, amount },
    { accountId: fromAccountId, amount: -amount },
  ];
}

function encodeCategorized(fields: Extract<EntryFields, { kind: CategoryKind }>, lookups: Lookups): Encoded {
  const { kind, mode, categoryId, account, amount, currency } = fields;
  const entered = (kind === "income" ? incomePostings : expensePostings)(categoryId, account.id, amount);
  // 外幣帳戶上的付款帳戶是外幣腳，小類吸收差額。
  const fxLeg = isForeign(account);
  const roles = entered.map((p) => (p.accountId === categoryId ? role("category", false, fxLeg) : role("account", fxLeg)));
  if (mode === "paid") {
    // GLOSSARY「電子支付」：照 App 顯示的實際台幣金額記，匯率 = 台幣 ÷ 原幣；只有小類那邊記原幣金額。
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
    // GLOSSARY「估算金額」：依交易日匯率換算；抓不到匯率時台幣金額先記 0。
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

/**
 * 轉帳。同幣別外幣帳戶之間：金額是原幣，台幣金額由換匯成本重算填入，沒有匯兌損益。
 * 兌換（GLOSSARY「兌換」）：台幣換外幣時台幣帳戶 −實付台幣，外幣帳戶 +同樣的台幣金額，原幣金額記換到的外幣；
 * 外幣換回台幣時台幣帳戶 +實收台幣，外幣帳戶依換匯成本扣，差額記在「匯兌損益」（ADR-0006），
 * 所以把外幣全部換回時，外幣帳戶的原幣餘額和台幣成本一起歸零。
 */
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

/**
 * 現金盤點（GLOSSARY「現金盤點」）：現金帳戶 −差額、「未記錄的現金支出」+差額。外幣現金帳戶那邊是外幣腳，
 * 台幣金額和付款一樣依換匯成本計算，由「未記錄的現金支出」吸收差額。
 */
function encodeCashCount(fields: Extract<EntryFields, { kind: typeof CASH_COUNT_KIND }>): Encoded {
  const { categoryId, account, difference } = fields;
  const fxLeg = isForeign(account);
  const side = (p: Posting) => (fxLeg ? atFxCost(p, account.currency as Currency) : home(p));
  return {
    postings: [side({ accountId: categoryId, amount: difference }), side({ accountId: account.id, amount: -difference })],
    roles: [role("category", false, fxLeg), role("account", fxLeg)],
  };
}

/**
 * 期初餘額：付款帳戶 +金額、equity −金額。外幣帳戶那邊另外記原幣金額，是外幣腳但台幣金額固定：
 * 期初餘額是換匯成本的起點。
 */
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

/** 編碼：依交易種類把欄位編成分錄，並給出每筆分錄的角色。 */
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

/** 記在外幣帳戶上的分錄是外幣腳。 */
const isFxLeg = (p: StoredPosting) => p.accountType === "asset" && p.accountCurrency !== HOME_CURRENCY;

/** 一筆分錄在這種交易裡的角色名稱。 */
function nameOf(kind: string, p: StoredPosting): Role["name"] {
  if (p.accountType === "asset") {
    if (kind !== "transfer") return "account";
    // 外幣那一邊的台幣金額還沒算出來時是 0，所以依原幣金額分辨轉出和轉入。
    return (p.foreign?.amount ?? p.amount) > 0 ? "to" : "from";
  }
  if (kind === "transfer" && p.accountType === "expense") return "fxGainLoss";
  if (kind === OPENING_BALANCE_KIND && p.accountType === "equity") return "equity";
  // 小類的帳戶類型和交易種類相同；現金盤點記在支出的系統小類。
  const categoryType = kind === CASH_COUNT_KIND ? "expense" : kind;
  if (p.accountType === categoryType) return "category";
  throw new Error(`${kind} 交易不該有記在 ${p.accountType} 帳戶上的分錄`);
}

/**
 * 角色：從 D1 讀回的分錄推出每筆的角色，只看交易種類、帳戶類型和幣別、正負號和有沒有原幣。
 * 只有一個外幣腳時，吸收差額的是第一個不是付款帳戶的分錄（小類、未記錄的現金支出、匯兌損益、equity），
 * 沒有時是另一個付款帳戶（台幣換外幣的台幣那邊）。
 */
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

/** 一筆交易從 D1 讀回的資料列 → 分錄和推出的角色。 */
export function storedEntry(kind: string, rows: PostingRow[]): Encoded & { postings: StoredPosting[] } {
  const postings = rows.map(storedPosting);
  return { postings, roles: rolesOf(kind, postings) };
}

/**
 * 套用換匯成本（fx-cost.ts 算出的 value）：外幣腳改成換匯成本算出的台幣金額、匯率和估算標記，
 * 吸收差額的分錄跟著改，分錄加總仍為 0。同幣別外幣帳戶之間的轉帳兩邊都是外幣腳，沒有吸收差額的分錄：
 * 轉入那邊 +台幣、轉出那邊 −同樣的台幣。回傳新的分錄，不改傳進來的；沒有外幣腳時原樣回傳一份。
 */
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

/** 扮演這個角色的分錄；沒有時是 undefined。 */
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
  // 換回台幣的兌換才有匯兌損益，外幣那邊的換匯成本算出來之前，它的金額還不是真的。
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

/** 解碼：分錄和角色 → 不含名稱的交易欄位。 */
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
      // 差額有正有負，不取絕對值。
      home: pending ? null : category.amount,
      isEstimate: category.isEstimate,
      foreign: category.foreign && { ...category.foreign },
    };
  }
  if (kind !== "expense" && kind !== "income") throw new Error(`不認得的交易種類 ${kind}`);
  const foreign = category.foreign && { ...category.foreign, amount: Math.abs(category.foreign.amount) };
  // 電子支付照實記的外幣付款只有小類那邊記原幣，台幣帳戶那邊是實際扣的台幣；
  // 估算的兩邊都記原幣，從外幣帳戶付的帳戶那邊也記原幣。
  const paid = header.paymentMethod === "epay" && foreign !== null && account.foreign === null;
  return {
    kind,
    categoryId: category.accountId,
    paymentAccountId: account.accountId,
    paymentMethod: header.paymentMethod,
    amount: foreign?.amount ?? Math.abs(category.amount),
    currency: foreign?.currency ?? HOME_CURRENCY,
    homeAmount: paid ? Math.abs(account.amount) : null,
    // 收入記在收入小類上是負的。
    home: pending ? null : Math.abs(category.amount),
    isEstimate: category.isEstimate,
    foreign,
  };
}

/** 快照要用到的交易表頭。現金盤點和期初餘額沒有標籤。 */
export type SnapshotHeader = { date: string; item: string; note: string | null; tagIds?: number[] };

/**
 * 稽核紀錄比對的欄位，一律從解碼後的交易欄位產生：寫入時解碼寫好的分錄，修改前解碼 D1 讀回的分錄，兩邊才對得上。
 * 標籤依 id 排序，換順序不算修改。只有部分交易有值的欄位（homeAmount、toAmount）沒有值時不放，
 * 舊交易的稽核紀錄才不會多出一個欄位（CODING_STANDARDS「交易的欄位」）。
 */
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

/** 寫入前的最後一道檢查：同一筆交易的分錄加總必須為 0，金額必須是整數。 */
export function assertBalanced(postings: Posting[]): void {
  if (postings.some((p) => !Number.isSafeInteger(p.amount))) {
    throw new ApiError(422, "UNBALANCED_POSTINGS", "分錄金額必須是整數");
  }
  const sum = postings.reduce((acc, p) => acc + p.amount, 0);
  if (sum !== 0) throw new ApiError(422, "UNBALANCED_POSTINGS", `分錄加總為 ${sum}，不是 0`);
}
