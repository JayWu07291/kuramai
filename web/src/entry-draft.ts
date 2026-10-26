/**
 * 記帳草稿：記帳頁正在填的一筆交易。起點是網址（Apple Pay 捷徑）或編輯中的交易，畫面的操作是 reducer 的動作，
 * 推導出畫面要顯示什麼、能不能存、要抓哪個匯率和換匯成本，以及要送出的交易和離線預覽。
 * 抓匯率和換匯成本的是記帳頁的 effect：草稿只說要抓什麼，抓到（或抓不到）再交給 reducer。
 * 記帳規則（幣別鎖定、照實記、轉帳能不能轉）用 entry-rules.ts，和 Worker 共用。
 */
import type {
  Bootstrap, Category, CategoryKind, EntryTransaction, FxState, ItemSuggestion, Kind, ManagedCategory, NewTransaction,
  PaymentAccount, Source, SuggestedPayment, Tag, Transaction,
} from "./api";
import { type CalcKey, dropTrailingOperator, type Entry, entryAmount, hasOperator, pressEntry, settle } from "./calculator";
import { estimateCaption, exchangeRateCaption, formatAmount, fxGainLossCaption } from "./fx";
import { editedPreview } from "./queued";
import type { Change } from "./sync/sync";
import { CURRENCIES, type Currency, estimate, HOME_CURRENCY } from "../../worker/src/currency";
import { type CurrencyLock, currencyLock, decimalsOf, entryRule, sameAccountProblem } from "../../worker/src/entry-rules";
import { valueAtCost } from "../../worker/src/fx-cost";
import { fitMethod, isPaymentMethod, PAYMENT_METHOD_LABELS, type PaymentMethod } from "../../worker/src/payment";

export type Payment = { accountId: number; method: PaymentMethod };

/** 轉帳的轉出和轉入帳戶。 */
export type Transfer = { fromAccountId: number; toAccountId: number };

export type Side = "from" | "to";

/**
 * 草稿的狀態。付款和轉帳帳戶兩組都有值，切換分頁時各自留著，狀態才不必分兩種。
 * bootstrap 是記帳頁手上的分類、付款帳戶和標籤（新增的小類和標籤也放進來）。
 */
export type Draft = {
  bootstrap: Bootstrap;
  kind: Kind;
  /** 轉帳沒有小類（null）。 */
  categoryId: number | null;
  item: string;
  note: string;
  date: string;
  tagIds: number[];
  /** 第一個金額框：兌換付出的金額、外幣交易的原幣金額。 */
  entry: Entry;
  /** 第二個金額框：兌換換到的金額，或電子支付付外幣的實際台幣金額。 */
  toEntry: Entry;
  /** 計算機正在輸入的那一邊。 */
  side: Side;
  payment: Payment;
  transfer: Transfer;
  /** 選的幣別；幣別鎖定時畫面用規則的幣別，換回可以選的帳戶時這個外幣還在。 */
  currency: Currency;
  /** 即時顯示估算用的匯率；抓不到時 rate 是 null。 */
  fxRate: { currency: Currency; date: string; rate: number | null } | null;
  /** 外幣帳戶在交易日之前的換匯成本；讀不到時 cost 是 null。 */
  fxCost: { accountId: number; date: string; cost: FxState | null } | null;
  /** 編輯中的交易（伺服器上的版本）；新增時是 null。 */
  editing: EntryTransaction | null;
};

const EMPTY: Entry = { expr: "", last: null };

// ── 起點 ─────────────────────────────────────────────────────────────

/** 和計算機一樣最多 9 位數。 */
const MAX_DIGITS = 9;

function parseAmount(raw: string | null): string {
  if (raw === null || !/^\d+(\.\d+)?$/.test(raw)) return "";
  const n = Number(raw);
  const normalized = String(n);
  if (n <= 0 || normalized.replace(".", "").length > MAX_DIGITS) return "";
  return normalized;
}

const findAccount = (accounts: PaymentAccount[], key: string | null) =>
  key === null ? undefined : accounts.find((a) => a.name === key) ?? accounts.find((a) => String(a.id) === key);

/**
 * 帳戶和付款方式：account 預設是這種交易上次用的帳戶（不在列表裡就用第一個），
 * method 沒帶時，上次支出用的帳戶沿用上次的付款方式；不合帳戶的規則時改用允許的第一個。
 */
function resolvePayment(bootstrap: Bootstrap, kind: CategoryKind, account?: PaymentAccount, method?: PaymentMethod): Payment {
  const { paymentDefaults: defaults } = bootstrap;
  const accounts = bootstrap.paymentAccounts;
  const chosen = (account && accounts.includes(account) ? account : undefined) ?? accounts.find((a) => a.id === defaults[kind].accountId) ?? accounts[0];
  const fallback = chosen.id === defaults.expense.accountId ? defaults.expense.method : null;
  return { accountId: chosen.id, method: fitMethod(chosen.isCash, method ?? fallback) };
}

/**
 * 記帳頁圖示格的小類：不分大類，依最近 90 天的筆數由多到少，筆數一樣時照大類和建立的順序。
 * 系統小類不列出（它由現金盤點使用）。編輯舊交易時，交易原本的小類封存了也要選得到，排在最後。
 */
function categoryChoices(bootstrap: Bootstrap, kind: CategoryKind, editing: EntryTransaction | null): Category[] {
  const groups = kind === "income" ? bootstrap.incomeGroups : bootstrap.expenseGroups;
  // sort 是穩定排序，筆數一樣時保留原本的順序。
  const listed = groups.flatMap((g) => g.categories.filter((c) => !c.isSystem)).sort((a, b) => b.uses - a.uses);
  const original = editing && editing.kind === kind ? editing.category : undefined;
  return original && !listed.some((c) => c.id === original.id) ? [...listed, original] : listed;
}

/** 新增時預設選的小類：圖示格的第一個，也就是最近 90 天最常用的；還沒有任何小類時是 null。 */
const defaultCategory = (bootstrap: Bootstrap, kind: CategoryKind): number | null =>
  categoryChoices(bootstrap, kind, null)[0]?.id ?? null;

/** 轉帳的預設值：從上次支出的付款帳戶，轉到排序第一個別的帳戶。 */
function defaultTransfer(bootstrap: Bootstrap): Transfer {
  const { accountId: fromAccountId } = resolvePayment(bootstrap, "expense");
  const to = bootstrap.paymentAccounts.find((a) => a.id !== fromAccountId) ?? bootstrap.paymentAccounts[0];
  return { fromAccountId, toAccountId: to.id };
}

const blank = (bootstrap: Bootstrap, date: string): Draft => ({
  bootstrap,
  kind: "expense",
  categoryId: null,
  item: "",
  note: "",
  date,
  tagIds: [],
  entry: EMPTY,
  toEntry: EMPTY,
  side: "from",
  payment: resolvePayment(bootstrap, "expense"),
  transfer: defaultTransfer(bootstrap),
  currency: HOME_CURRENCY,
  fxRate: null,
  fxCost: null,
  editing: null,
});

/**
 * 新增：預設是全域上次使用的付款帳戶和付款方式，再用網址參數覆蓋。網址參數給 Apple Pay 捷徑用：
 * amount、item、account（名稱或 id）、kind、method。不合法的參數只忽略那一個，不讓整頁壞掉。
 */
export function startNew(bootstrap: Bootstrap, search: string, date: string): Draft {
  const params = new URLSearchParams(search);
  const kind: CategoryKind = params.get("kind") === "income" ? "income" : "expense";
  const rawMethod = params.get("method");
  const account = findAccount(bootstrap.paymentAccounts, params.get("account"));
  return {
    ...blank(bootstrap, date),
    kind,
    entry: { expr: parseAmount(params.get("amount")), last: null },
    item: params.get("item")?.trim() ?? "",
    payment: resolvePayment(bootstrap, kind, account, isPaymentMethod(rawMethod) ? rawMethod : undefined),
    categoryId: defaultCategory(bootstrap, kind),
  };
}

/**
 * 編輯：帶入交易原本的內容。品項就是小類名時（記帳時沒填）留空，和新增時一樣。
 * 收入沒有付款方式，照帳戶的規則補一個，切回支出時才有值。記在封存帳戶或小類上的舊交易也要選得到：
 * 小類由 categoryChoices 補上；帳戶不在列表裡時用預設帳戶。
 */
export function startEditing(tx: EntryTransaction, bootstrap: Bootstrap): Draft {
  const common = {
    ...blank(bootstrap, tx.date),
    editing: tx,
    note: tx.note ?? "",
    tagIds: tx.tags.map((t) => t.id),
  };
  if (tx.kind === "transfer") {
    return {
      ...common,
      kind: tx.kind,
      entry: { expr: String(tx.foreign?.amount ?? tx.exchange?.from.amount ?? tx.amount), last: null },
      toEntry: { expr: tx.exchange ? String(tx.exchange.to.amount) : "", last: null },
      item: tx.item,
      transfer: { fromAccountId: tx.fromAccount.id, toAccountId: tx.toAccount.id },
    };
  }
  const account = bootstrap.paymentAccounts.find((a) => a.id === tx.paymentAccount.id);
  return {
    ...common,
    kind: tx.kind,
    // 外幣交易改的是原幣金額；台幣交易一定有金額。
    entry: { expr: String(tx.foreign?.amount ?? tx.amount ?? ""), last: null },
    // 電子支付付外幣時，第二個金額框是實際扣的台幣金額。
    toEntry: { expr: tx.homeAmount === null ? "" : String(tx.homeAmount), last: null },
    currency: tx.foreign?.currency ?? HOME_CURRENCY,
    item: tx.item === tx.category.name ? "" : tx.item,
    payment: resolvePayment(bootstrap, tx.kind, account, tx.paymentMethod ?? undefined),
    categoryId: tx.category.id,
    // 先用交易存的匯率，離線時估算也看得到；連得上時換成 API 的。
    fxRate: tx.foreign ? { currency: tx.foreign.currency, date: tx.date, rate: tx.foreign.rate } : null,
  };
}

// ── 動作 ─────────────────────────────────────────────────────────────

export type DraftAction =
  | { type: "kind"; kind: Kind }
  | { type: "key"; key: CalcKey }
  | { type: "side"; side: Side }
  | { type: "account"; accountId: number }
  | { type: "method"; method: PaymentMethod }
  | { type: "transfer"; transfer: Transfer }
  | { type: "currency"; currency: Currency }
  | { type: "category"; categoryId: number }
  | { type: "item"; item: string }
  | { type: "pickItem"; suggestion: ItemSuggestion }
  | { type: "note"; note: string }
  | { type: "date"; date: string }
  | { type: "tags"; tagIds: number[] }
  | { type: "tagCreated"; tag: Tag }
  | { type: "categoryCreated"; category: ManagedCategory }
  | { type: "bootstrap"; bootstrap: Bootstrap }
  | { type: "fxRate"; currency: Currency; date: string; rate: number | null }
  | { type: "fxRateFailed"; currency: Currency; date: string }
  | { type: "fxCost"; accountId: number; date: string; cost: FxState | null };

/** 上次金額只在品項、小類不變而且是台幣時才算數。 */
const dropLast = (draft: Draft): Draft => ({ ...draft, entry: { ...draft.entry, last: null } });

/** 換付款帳戶：付款方式沿用目前的，不合新帳戶的規則時改用帳戶允許的第一個。 */
function choosePayment(accounts: PaymentAccount[], current: Payment, accountId: number): Payment {
  const account = accounts.find((a) => a.id === accountId);
  if (!account) return current;
  return { accountId, method: fitMethod(account.isCash, current.method) };
}

/** 點常用品項時帶入這個品項上次用的付款帳戶和付款方式；收入沒有付款方式，照帳戶的規則補上。 */
function suggestedPayment(accounts: PaymentAccount[], current: Payment, suggested: SuggestedPayment): Payment {
  const account = accounts.find((a) => a.id === suggested.accountId);
  if (!account) return current;
  return { accountId: account.id, method: fitMethod(account.isCash, suggested.method ?? current.method) };
}

/** 新增的小類先放進它的大類（系統小類前面），馬上出現在圖示格裡。 */
function withCategory(bootstrap: Bootstrap, kind: Kind, created: ManagedCategory): Bootstrap {
  const { groupId, archived: _archived, ...category } = created;
  const key = kind === "income" ? "incomeGroups" : "expenseGroups";
  return {
    ...bootstrap,
    [key]: bootstrap[key].map((g) =>
      g.id === groupId && !g.categories.some((c) => c.id === category.id)
        ? { ...g, categories: [...g.categories.filter((c) => !c.isSystem), category, ...g.categories.filter((c) => c.isSystem)] }
        : g,
    ),
  };
}

export function reduceDraft(draft: Draft, action: DraftAction): Draft {
  const { bootstrap } = draft;
  switch (action.type) {
    case "kind": {
      const next = action.kind;
      return {
        ...draft,
        kind: next,
        // 支出和收入預設選新分頁最常用的小類；轉帳沒有小類。
        categoryId: next === "transfer" ? null : defaultCategory(bootstrap, next),
        item: "",
        entry: { ...draft.entry, last: null },
        // 收入和支出的預設帳戶不同（上一筆收入存入的帳戶、上一筆支出的付款帳戶）。轉帳的帳戶另外記，切回來還在。
        payment: next === "transfer" ? draft.payment : resolvePayment(bootstrap, next),
        // 第二個金額框（兌換換到的、電子支付的台幣）屬於原本的分頁。
        toEntry: EMPTY,
        side: "from",
      };
    }
    case "key": {
      // 只有一個金額框時，計算機一律輸入第一個。
      if (activeSide(draft) === "to") return { ...draft, toEntry: pressEntry(draft.toEntry, action.key) };
      return { ...draft, entry: pressEntry(draft.entry, action.key) };
    }
    case "side":
      return { ...draft, side: action.side };
    case "account":
      return { ...draft, payment: choosePayment(bootstrap.paymentAccounts, draft.payment, action.accountId) };
    case "method":
      return { ...draft, payment: { ...draft.payment, method: action.method } };
    case "transfer":
      return { ...draft, transfer: action.transfer };
    case "currency": {
      // 上次金額是台幣，換成外幣就不算數。
      const next = { ...draft, currency: action.currency };
      return action.currency === HOME_CURRENCY ? next : dropLast(next);
    }
    case "category":
      // 上次金額屬於原本小類的品項，換小類就不算數。品項留著，網址參數（Apple Pay 捷徑）帶入的品項才不會被清掉。
      return dropLast({ ...draft, categoryId: action.categoryId });
    case "item":
      // 自己打品項或換回小類名時，上次金額就不算數了。
      return dropLast({ ...draft, item: action.item });
    case "pickItem": {
      const s = action.suggestion;
      return {
        ...draft,
        item: s.item,
        // 上次金額是台幣，記外幣時不帶入。
        entry: { ...draft.entry, last: amountCurrency(draft) === HOME_CURRENCY ? s.lastAmount : null },
        payment: suggestedPayment(bootstrap.paymentAccounts, draft.payment, s.payment),
      };
    }
    case "note":
      return { ...draft, note: action.note };
    case "date":
      return { ...draft, date: action.date };
    case "tags":
      return { ...draft, tagIds: action.tagIds };
    case "tagCreated": {
      const { tag } = action;
      const tags = bootstrap.tags.some((t) => t.id === tag.id) ? bootstrap.tags : [...bootstrap.tags, tag];
      return {
        ...draft,
        bootstrap: { ...bootstrap, tags },
        tagIds: draft.tagIds.includes(tag.id) ? draft.tagIds : [...draft.tagIds, tag.id],
      };
    }
    case "categoryCreated":
      return dropLast({ ...draft, bootstrap: withCategory(bootstrap, draft.kind, action.category), categoryId: action.category.id });
    case "bootstrap":
      return { ...draft, bootstrap: action.bootstrap };
    case "fxRate":
      return { ...draft, fxRate: { currency: action.currency, date: action.date, rate: action.rate } };
    case "fxRateFailed": {
      // 讀不到時保留手上的匯率（編輯時是交易存的），沒有才算抓不到。
      const { fxRate } = draft;
      const kept = fxRate?.currency === action.currency && fxRate.date === action.date && fxRate.rate !== null;
      return kept ? draft : { ...draft, fxRate: { currency: action.currency, date: action.date, rate: null } };
    }
    case "fxCost":
      return { ...draft, fxCost: { accountId: action.accountId, date: action.date, cost: action.cost } };
  }
}

// ── 推導 ─────────────────────────────────────────────────────────────

const accountOf = (draft: Draft, id: number) => draft.bootstrap.paymentAccounts.find((a) => a.id === id);

/** 轉帳的記帳規則；帳戶還沒查到時只看是不是同一個帳戶。 */
function transferRule(draft: Draft) {
  const { fromAccountId, toAccountId } = draft.transfer;
  const from = accountOf(draft, fromAccountId);
  const to = accountOf(draft, toAccountId);
  return from && to ? entryRule({ kind: "transfer", from, to }) : sameAccountProblem(fromAccountId, toAccountId);
}

/** 支出、收入的幣別規則；可以自由選或是轉帳時是 null。 */
function lockOf(draft: Draft): CurrencyLock | null {
  const account = accountOf(draft, draft.payment.accountId);
  return draft.kind === "transfer" || !account ? null : currencyLock(draft.kind, account);
}

/** 轉帳的種類（transfer、moved、exchange）；不能轉時是 null。 */
function transferMode(draft: Draft) {
  const rule = transferRule(draft);
  return rule?.ok ? rule.mode : rule === null ? "transfer" : null;
}

/**
 * 金額框的幣別：支出和收入是鎖定或選的幣別；同幣別外幣帳戶之間的轉帳是原幣，其他轉帳是台幣
 * （兌換的兩個框各有幣別，見 exchangeOf）。
 */
function amountCurrency(draft: Draft): Currency {
  if (draft.kind !== "transfer") return lockOf(draft)?.currency ?? draft.currency;
  return transferMode(draft) === "moved" ? (accountOf(draft, draft.transfer.fromAccountId)!.currency as Currency) : HOME_CURRENCY;
}

/**
 * 支出、收入照什麼規則記（entry-rules.ts 的 mode）：home、estimate、paid（電子支付照實記）、fxCost；
 * 是轉帳或付款帳戶還沒查到時是 null。
 */
function categorizedMode(draft: Draft, currency: Currency) {
  const account = accountOf(draft, draft.payment.accountId);
  if (draft.kind === "transfer" || !account) return null;
  const rule = entryRule({ kind: draft.kind, account, method: draft.kind === "expense" ? draft.payment.method : null, currency });
  return rule.ok ? rule.mode : null;
}

/** 第一個外幣，代表「任何一個外幣」：照實記的規則不看是哪個外幣。 */
const FOREIGN_SAMPLE = CURRENCIES.find((c) => c.code !== HOME_CURRENCY)!.code;

/** 兌換的兩邊幣別；不是兌換時是 null。 */
function exchangeOf(draft: Draft): { from: Currency; to: Currency } | null {
  if (draft.kind !== "transfer") return null;
  const rule = transferRule(draft);
  if (!rule || !rule.ok || rule.mode !== "exchange" || !rule.second) return null;
  return { from: rule.currency, to: rule.second.currency };
}

/** 兌換和電子支付付外幣有第二個金額框；沒有時計算機一律輸入第一個。 */
function activeSide(draft: Draft): Side {
  const twoAmounts = exchangeOf(draft) !== null || categorizedMode(draft, amountCurrency(draft)) === "paid";
  return twoAmounts ? draft.side : "from";
}

/** 金額框的數字：還沒輸入時是「0」，算式中途算不出來時是「…」，負號用「−」。 */
const showAmount = (shown: number | null, expr: string) =>
  shown === null ? (expr ? "…" : "0") : `${shown < 0 ? "−" : ""}${formatAmount(Math.abs(shown))}`;

/** 外幣帳戶付款用的匯率和台幣金額（正的）：undefined 時還在讀，null 時讀不到；isEstimate 是改用市場匯率。 */
type FxCostValue = { rate: number | null | undefined; isEstimate: boolean; homeAmount: number | null | undefined };

/**
 * 外幣帳戶付款的匯率和台幣金額，和伺服器重算用同一條規則（fx-cost.ts 的 valueAtCost）：交易日之前的原幣餘額
 * 夠付時用換匯成本，不夠或還沒換匯時改用市場匯率估算。inflow 是錢流入外幣帳戶（收入、同幣別外幣帳戶之間的轉帳）。
 */
function fxCostValue(amount: number, cost: FxState | null | undefined, market: number | null | undefined, inflow: boolean): FxCostValue {
  if (cost === undefined) return { rate: undefined, isEstimate: false, homeAmount: undefined };
  if (cost === null) return { rate: null, isEstimate: false, homeAmount: null };
  const atCost = valueAtCost(inflow ? amount : -amount, cost);
  if (atCost) return { rate: atCost.rate, isEstimate: false, homeAmount: Math.abs(atCost.amount) };
  return { rate: market, isEstimate: true, homeAmount: market == null ? market : estimate(amount, market) };
}

/** 外幣帳戶付款時金額框下面那行：「≈ NT$2,504・換匯成本」；改用市場匯率時和刷卡一樣寫估算。 */
function fxCostCaption(amount: number | null, value: FxCostValue): string {
  if (amount === null) return "";
  if (value.isEstimate) return estimateCaption(amount, value.rate);
  if (value.homeAmount === undefined) return "≈ NT$…・換匯成本";
  if (value.homeAmount === null) return "台幣金額存檔後算出";
  return `≈ NT$${formatAmount(value.homeAmount)}・換匯成本`;
}

/** 兩個金額框裡的一個：兌換的付出和換到、電子支付付外幣的原幣和台幣。 */
export type AmountBoxView = {
  label: string;
  currency: Currency;
  value: string;
  expr: string;
  problem: string | null;
  empty: boolean;
  active: boolean;
  side: Side;
};

/** 第一列的金額區。 */
export type AmountsView =
  /** 帳戶的組合不能轉帳：不顯示金額，直接寫原因。 */
  | { type: "blocked"; message: string }
  /** 兩個金額框；small 時兩個框一起縮小（電子支付付外幣的長金額）。 */
  | { type: "two"; boxes: [AmountBoxView, AmountBoxView]; small: boolean }
  /** 一個金額框：caption 是算式、「上次金額」或幣別，estimate 是台幣估算或換匯成本。 */
  | { type: "one"; value: string; caption: string; estimate: string; problem: string | null; empty: boolean; foreign: boolean };

export type DraftView = {
  categories: Category[];
  category: Category | undefined;
  /** 金額框和幣別按鈕的幣別。 */
  currency: Currency;
  /** 依換匯成本換算（外幣帳戶付款、同幣別外幣帳戶之間的轉帳）：幣別按鈕畫虛線框。 */
  currencyFixed: boolean;
  lock: CurrencyLock | null;
  /** 從台幣銀行帳戶用電子支付付款：幣別清單說明外幣照實記。 */
  epayFromHome: boolean;
  /** 電子支付付外幣：兩個金額框，第一列放不下小類圖示，品項框比較窄。 */
  paidAtHome: boolean;
  amounts: AmountsView;
  /** 兌換時常用品項那一列的匯率（和編輯時存下來的匯兌損益）；不是兌換時是 null。 */
  rateCaption: string | null;
  /** 摘要列付款按鈕的文字；轉帳是 null。 */
  paymentLabel: string | null;
  tagNames: string;
  /** 轉帳的組合不能轉時，計算機也不能輸入。 */
  blocked: boolean;
  canSave: boolean;
  /** 要抓的匯率；不用時是 null。 */
  fxRateRequest: { currency: Currency; date: string } | null;
  /** 要抓的換匯成本；txId 是編輯中的交易（不算進交易日之前的狀態）。 */
  fxCostRequest: { accountId: number; date: string; txId?: string } | null;
};

/** 摘要列付款按鈕的文字：現金帳戶只能現金付款，所以只顯示帳戶名稱。 */
function paymentLabel(draft: Draft): string | null {
  if (draft.kind === "transfer") return null;
  const account = accountOf(draft, draft.payment.accountId);
  if (!account) return "付款";
  if (draft.kind === "income") return `存入 ${account.name}`;
  return account.isCash ? account.name : `${account.name}・${PAYMENT_METHOD_LABELS[draft.payment.method]}`;
}

/** 推導的全部中間值，畫面（viewOf）和送出（submissionOf）共用。 */
function derive(draft: Draft) {
  const { kind, date, editing, transfer } = draft;
  const isTransfer = kind === "transfer";
  const categories = isTransfer ? [] : categoryChoices(draft.bootstrap, kind, editing);
  const category = categories.find((c) => c.id === draft.categoryId);
  const lock = lockOf(draft);
  const exchange = exchangeOf(draft);
  const currency = amountCurrency(draft);
  // 同幣別外幣帳戶之間的轉帳：一個金額框，金額是原幣，和外幣帳戶付款一樣依換匯成本換算台幣。
  const moved = isTransfer && currency !== HOME_CURRENCY;
  const fxCostPriced = lock?.fixed === true || moved;
  const foreign = currency !== HOME_CURRENCY;
  const paidAtHome = categorizedMode(draft, currency) === "paid";
  const twoAmounts = exchange !== null || paidAtHome;
  const side = twoAmounts ? draft.side : "from";
  // 外幣金額可以有兩位小數；電子支付付外幣的第二個框是台幣。
  const decimals = decimalsOf(exchange ? exchange.from : currency);
  const toDecimals = decimalsOf(exchange ? exchange.to : HOME_CURRENCY);
  const { amount, problem } = entryAmount(draft.entry, decimals);
  const { amount: toAmount, problem: toProblem } = entryAmount(draft.toEntry, toDecimals);

  const rate = foreign && draft.fxRate?.currency === currency && draft.fxRate.date === date ? draft.fxRate.rate : undefined;
  // 換匯成本是幣別的，同幣別的轉帳讀轉出帳戶的。
  const fxCostAccount = moved ? transfer.fromAccountId : fxCostPriced ? draft.payment.accountId : undefined;
  const cost =
    fxCostAccount !== undefined && draft.fxCost?.accountId === fxCostAccount && draft.fxCost.date === date ? draft.fxCost.cost : undefined;
  // 收入和同幣別的轉帳是流入，有換匯成本就用。
  const fxValue = fxCostPriced && amount !== null ? fxCostValue(amount, cost, rate, moved || kind === "income") : null;

  const rule = isTransfer ? transferRule(draft) : null;
  const transferIssue = rule && !rule.ok ? rule.message : null;
  const ready = isTransfer ? transferIssue === null : category !== undefined;
  const amountsReady = amount !== null && problem === null && (!twoAmounts || (toAmount !== null && toProblem === null));

  return {
    categories, category, lock, exchange, currency, moved, fxCostPriced, foreign, paidAtHome, twoAmounts, side,
    decimals, toDecimals, amount, problem, toAmount, toProblem, rate, fxCostAccount, fxValue, transferIssue,
    canSave: ready && amountsReady,
  };
}

/** 編輯中的兌換存下來的匯兌損益；帳戶或金額改過、或不是換回台幣時是 null。 */
function savedFxGainLoss(draft: Draft, amount: number | null, toAmount: number | null): number | null {
  const { editing, transfer } = draft;
  return editing?.kind === "transfer" && editing.fxGainLoss && editing.exchange &&
    transfer.fromAccountId === editing.fromAccount.id && transfer.toAccountId === editing.toAccount.id &&
    amount === editing.exchange.from.amount && toAmount === editing.exchange.to.amount
    ? editing.fxGainLoss.amount
    : null;
}

export function viewOf(draft: Draft): DraftView {
  const d = derive(draft);
  const { entry, toEntry } = draft;
  // 點常用品項帶入的上次金額：還沒輸入時用淡色顯示，直接按 OK 就用它記帳。
  const showLast = entry.expr === "" && entry.last !== null;
  // 算式還沒打完時（例如 87+），先顯示前面那段的結果。
  const shown = showLast ? entry.last : settle(dropTrailingOperator(entry.expr), d.decimals).amount;
  const toShown = settle(dropTrailingOperator(toEntry.expr), d.toDecimals).amount;

  const box = (side: Side, label: string, currency: Currency): AmountBoxView => {
    const e = side === "from" ? entry : toEntry;
    return {
      side,
      label,
      currency,
      value: showAmount(side === "from" ? shown : toShown, e.expr),
      expr: e.expr,
      problem: side === "from" ? d.problem : d.toProblem,
      empty: e.expr === "",
      active: d.side === side,
    };
  };

  let amounts: AmountsView;
  if (d.transferIssue !== null) amounts = { type: "blocked", message: d.transferIssue };
  else if (d.exchange) amounts = { type: "two", boxes: [box("from", "付出", d.exchange.from), box("to", "換到", d.exchange.to)], small: false };
  else if (d.paidAtHome) {
    const boxes: [AmountBoxView, AmountBoxView] = [box("from", "原幣", d.currency), box("to", "台幣", HOME_CURRENCY)];
    // 電子支付付外幣的兩個框比較窄：任一邊超過 7 個字元時兩邊一起縮小。
    amounts = { type: "two", boxes, small: boxes.some((b) => b.value.length > 7) };
  } else {
    amounts = {
      type: "one",
      value: showAmount(shown, entry.expr),
      // 同幣別外幣帳戶之間的轉帳沒有幣別按鈕，小字先寫幣別。
      caption: showLast ? "上次金額" : [d.moved && d.currency, hasOperator(entry.expr) && entry.expr].filter(Boolean).join(" "),
      estimate: d.fxValue ? fxCostCaption(d.amount, d.fxValue) : d.foreign ? estimateCaption(d.amount, d.rate) : "",
      problem: d.problem,
      empty: entry.expr === "",
      foreign: d.foreign,
    };
  }

  const gainLoss = savedFxGainLoss(draft, d.amount, d.toAmount);
  const rateCaption = d.exchange
    ? exchangeRateCaption(d.exchange.from, d.exchange.to, d.amount, d.toAmount) +
      (gainLoss !== null ? `・${fxGainLossCaption(gainLoss)}` : "")
    : null;
  const account = accountOf(draft, draft.payment.accountId);

  return {
    categories: d.categories,
    category: d.category,
    currency: d.currency,
    currencyFixed: d.fxCostPriced,
    lock: d.lock,
    epayFromHome: !!account && draft.kind !== "transfer" && categorizedMode(draft, FOREIGN_SAMPLE) === "paid",
    paidAtHome: d.paidAtHome,
    amounts,
    rateCaption,
    paymentLabel: paymentLabel(draft),
    tagNames: draft.bootstrap.tags.filter((t) => draft.tagIds.includes(t.id)).map((t) => `#${t.name}`).join(" "),
    blocked: d.transferIssue !== null,
    canSave: d.canSave,
    fxRateRequest: d.foreign ? { currency: d.currency, date: draft.date } : null,
    fxCostRequest:
      d.fxCostAccount === undefined
        ? null
        : { accountId: d.fxCostAccount, date: draft.date, ...(draft.editing ? { txId: draft.editing.id } : {}) },
  };
}

// ── 送出 ─────────────────────────────────────────────────────────────

/**
 * 還在排隊的新交易，在伺服器回傳之前先顯示的樣子；新交易在伺服器上也是未對帳。
 * 外幣支出用記帳頁抓到的 rate 換算（刷卡是市場匯率的估算；從外幣帳戶付是換匯成本，isEstimate 是 false），
 * 沒抓到時台幣金額先留空，和伺服器一樣。
 */
function previewOf(
  body: NewTransaction,
  { category, accounts, tags, rate, isEstimate }: {
    category: Category | undefined;
    accounts: PaymentAccount[];
    tags: Tag[];
    rate: number | null;
    isEstimate: boolean;
  },
  now: string,
): Transaction {
  const account = (id: number) => ({ id, name: accounts.find((a) => a.id === id)?.name ?? "" });
  const base = {
    id: body.id,
    date: body.date,
    item: body.item,
    note: body.note,
    tags: tags.filter((t) => body.tagIds.includes(t.id)),
    status: "pending" as const,
    source: body.source,
    version: 0,
    createdAt: now,
    updatedAt: now,
  };
  if (body.kind === "transfer") {
    const common = { ...base, kind: body.kind, fromAccount: account(body.fromAccountId), toAccount: account(body.toAccountId) };
    const currencyOf = (id: number) => (accounts.find((a) => a.id === id)?.currency ?? HOME_CURRENCY) as Currency;
    if (body.toAmount === null) {
      const currency = currencyOf(body.fromAccountId);
      if (currency === HOME_CURRENCY) return { ...common, amount: body.amount, exchange: null, foreign: null, fxGainLoss: null };
      // 同幣別外幣帳戶之間：台幣金額依換匯成本換算，還沒讀到時和伺服器一樣先記 0。
      const amount = rate === null ? 0 : estimate(body.amount, rate);
      return { ...common, amount, exchange: null, foreign: { currency, amount: body.amount, rate }, fxGainLoss: null };
    }
    // 兌換：台幣金額是台幣那一邊的金額。
    const from = { currency: currencyOf(body.fromAccountId), amount: body.amount };
    const to = { currency: currencyOf(body.toAccountId), amount: body.toAmount };
    const [home, foreign] = from.currency === HOME_CURRENCY ? [from, to] : [to, from];
    return { ...common, amount: home.amount, exchange: { from, to, rate: home.amount / foreign.amount }, foreign: null, fxGainLoss: null };
  }
  if (!category) throw new Error("支出和收入的預覽需要小類");
  if (body.paymentAccountId === null) throw new Error("預覽需要付款帳戶");
  // 電子支付付外幣照 App 顯示的實際台幣金額記，匯率 = 台幣 ÷ 原幣，不是估算。
  const { homeAmount } = body;
  const foreign =
    body.currency === HOME_CURRENCY
      ? null
      : { currency: body.currency, amount: body.amount, rate: homeAmount !== null ? homeAmount / body.amount : rate };
  return {
    ...base,
    kind: body.kind,
    amount: homeAmount ?? (foreign ? (rate === null ? null : estimate(body.amount, rate)) : body.amount),
    isEstimate: foreign !== null && homeAmount === null && isEstimate,
    foreign,
    category: { id: category.id, name: category.name, icon: category.icon, color: category.color },
    paymentAccount: account(body.paymentAccountId),
    paymentMethod: body.paymentMethod,
    homeAmount,
  };
}

/**
 * 要送出的變更：新增時是 body，修改時是整組欄位的 patch（沒改到的欄位伺服器不會寫進稽核紀錄），
 * 帶著現在看到的 version，別的裝置改過時會 409。兩者都附上離線預覽。不能存時是 null。
 * id 是新交易的 UUID（同步模組送出時沿用），now 是預覽的建立時間。
 */
export function submissionOf(
  draft: Draft,
  { id, source, now }: { id: string; source: Source; now: string },
): Extract<Change, { type: "create" | "update" }> | null {
  const d = derive(draft);
  if (!d.canSave || d.amount === null) return null;
  const { kind, editing, transfer } = draft;
  const common = { date: draft.date, note: draft.note.trim() || null, amount: d.amount, tagIds: draft.tagIds, source };
  const fields =
    kind === "transfer"
      ? // 轉帳畫面沒有品項框；編輯時保留原本的品項。
        { kind, ...common, item: draft.item.trim(), ...transfer, toAmount: d.exchange ? d.toAmount : null }
      : {
          kind,
          ...common,
          // 品項沒填時用小類名（GLOSSARY「品項」）。
          item: draft.item.trim() || d.category!.name,
          categoryId: d.category!.id,
          paymentAccountId: draft.payment.accountId,
          // 收入沒有付款方式。
          paymentMethod: kind === "expense" ? draft.payment.method : null,
          currency: d.currency,
          homeAmount: d.paidAtHome ? d.toAmount : null,
        };
  const body = { id: editing?.id ?? id, ...fields } as NewTransaction;
  // 外幣帳戶依換匯成本換算（原幣餘額不夠時是市場匯率的估算），刷卡付外幣是估算。
  const preview = previewOf(
    body,
    {
      category: d.category,
      accounts: draft.bootstrap.paymentAccounts,
      tags: draft.bootstrap.tags,
      rate: (d.fxValue ? d.fxValue.rate : d.rate) ?? null,
      isEstimate: d.fxValue ? d.fxValue.isEstimate : true,
    },
    now,
  );
  if (!editing) return { type: "create", id: body.id, body, preview };
  return { type: "update", id: editing.id, patch: { ...fields, version: editing.version }, preview: editedPreview(editing, preview) };
}
