import type {
  Bootstrap, Category, CategoryKind, EntryTransaction, FxState, ItemSuggestion, Kind, ManagedCategory, NewTransaction,
  PaymentAccount, Source, SuggestedPayment, Tag, Transaction,
} from "./api";
import { type CalcKey, dropTrailingOperator, type Entry, entryAmount, hasOperator, pressEntry, settle } from "./calculator";
import { shiftDay } from "./dates";
import { estimateCaption, exchangeRateCaption, formatAmount, fxCostCaption, type FxCostValue, fxGainLossCaption } from "./fx";
import { editedPreview } from "./queued";
import type { Change } from "./sync/sync";
import { CURRENCIES, type Currency, estimate, HOME_CURRENCY } from "../../worker/src/currency";
import { type CurrencyLock, currencyLock, decimalsOf, entryRule, sameAccountProblem } from "../../worker/src/entry-rules";
import { valueAtCost } from "../../worker/src/fx-cost";
import { fitMethod, isPaymentMethod, PAYMENT_METHOD_LABELS, type PaymentMethod } from "../../worker/src/payment";

export type Payment = { accountId: number; method: PaymentMethod };

export type Transfer = { fromAccountId: number; toAccountId: number };

export type Side = "from" | "to";

export type Draft = {
  bootstrap: Bootstrap;
  kind: Kind;
  categoryId: number | null;
  item: string;
  note: string;
  date: string;
  tagIds: number[];
  entry: Entry;
  toEntry: Entry;
  side: Side;
  payment: Payment;
  transfer: Transfer;
  currency: Currency;
  fxRate: { currency: Currency; date: string; rate: number | null } | null;
  fxCost: { accountId: number; date: string; cost: FxState | null } | null;
  editing: EntryTransaction | null;
};

const EMPTY: Entry = { expr: "", last: null };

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

function resolvePayment(bootstrap: Bootstrap, kind: CategoryKind, account?: PaymentAccount, method?: PaymentMethod): Payment {
  const { paymentDefaults: defaults } = bootstrap;
  const accounts = bootstrap.paymentAccounts;
  const chosen = (account && accounts.includes(account) ? account : undefined) ?? accounts.find((a) => a.id === defaults[kind].accountId) ?? accounts[0];
  const fallback = chosen.id === defaults.expense.accountId ? defaults.expense.method : null;
  return { accountId: chosen.id, method: fitMethod(chosen.isCash, method ?? fallback) };
}

function categoryChoices(bootstrap: Bootstrap, kind: CategoryKind, editing: EntryTransaction | null): Category[] {
  const groups = kind === "income" ? bootstrap.incomeGroups : bootstrap.expenseGroups;
  const listed = groups.flatMap((g) => g.categories.filter((c) => !c.isSystem)).sort((a, b) => b.uses - a.uses);
  const original = editing && editing.kind === kind ? editing.category : undefined;
  return original && !listed.some((c) => c.id === original.id) ? [...listed, original] : listed;
}

const defaultCategory = (bootstrap: Bootstrap, kind: CategoryKind): number | null =>
  categoryChoices(bootstrap, kind, null)[0]?.id ?? null;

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
    entry: { expr: String(tx.foreign?.amount ?? tx.amount ?? ""), last: null },
    toEntry: { expr: tx.homeAmount === null ? "" : String(tx.homeAmount), last: null },
    currency: tx.foreign?.currency ?? HOME_CURRENCY,
    item: tx.item === tx.category.name ? "" : tx.item,
    payment: resolvePayment(bootstrap, tx.kind, account, tx.paymentMethod ?? undefined),
    categoryId: tx.category.id,
    fxRate: tx.foreign ? { currency: tx.foreign.currency, date: tx.date, rate: tx.foreign.rate } : null,
  };
}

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
  | { type: "shiftDate"; days: number }
  | { type: "tags"; tagIds: number[] }
  | { type: "tagCreated"; tag: Tag }
  | { type: "categoryCreated"; category: ManagedCategory }
  | { type: "bootstrap"; bootstrap: Bootstrap }
  | { type: "fxRate"; currency: Currency; date: string; rate: number | null }
  | { type: "fxRateFailed"; currency: Currency; date: string }
  | { type: "fxCost"; accountId: number; date: string; cost: FxState | null };

const dropLast = (draft: Draft): Draft => ({ ...draft, entry: { ...draft.entry, last: null } });

function choosePayment(accounts: PaymentAccount[], current: Payment, accountId: number): Payment {
  const account = accounts.find((a) => a.id === accountId);
  if (!account) return current;
  return { accountId, method: fitMethod(account.isCash, current.method) };
}

function suggestedPayment(accounts: PaymentAccount[], current: Payment, suggested: SuggestedPayment): Payment {
  const account = accounts.find((a) => a.id === suggested.accountId);
  if (!account) return current;
  return { accountId: account.id, method: fitMethod(account.isCash, suggested.method ?? current.method) };
}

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
        categoryId: next === "transfer" ? null : defaultCategory(bootstrap, next),
        item: "",
        entry: { ...draft.entry, last: null },
        payment: next === "transfer" ? draft.payment : resolvePayment(bootstrap, next),
        toEntry: EMPTY,
        side: "from",
      };
    }
    case "key": {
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
      const next = { ...draft, currency: action.currency };
      return action.currency === HOME_CURRENCY ? next : dropLast(next);
    }
    case "category":
      return dropLast({ ...draft, categoryId: action.categoryId });
    case "item":
      return dropLast({ ...draft, item: action.item });
    case "pickItem": {
      const s = action.suggestion;
      return {
        ...draft,
        item: s.item,
        entry: { ...draft.entry, last: amountCurrency(draft) === HOME_CURRENCY ? s.lastAmount : null },
        payment: suggestedPayment(bootstrap.paymentAccounts, draft.payment, s.payment),
      };
    }
    case "note":
      return { ...draft, note: action.note };
    case "date":
      return { ...draft, date: action.date };
    case "shiftDate":
      return { ...draft, date: shiftDay(draft.date, action.days) };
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
      const { fxRate } = draft;
      const kept = fxRate?.currency === action.currency && fxRate.date === action.date && fxRate.rate !== null;
      return kept ? draft : { ...draft, fxRate: { currency: action.currency, date: action.date, rate: null } };
    }
    case "fxCost":
      return { ...draft, fxCost: { accountId: action.accountId, date: action.date, cost: action.cost } };
  }
}

const accountOf = (draft: Draft, id: number) => draft.bootstrap.paymentAccounts.find((a) => a.id === id);

function transferRule(draft: Draft) {
  const { fromAccountId, toAccountId } = draft.transfer;
  const from = accountOf(draft, fromAccountId);
  const to = accountOf(draft, toAccountId);
  return from && to ? entryRule({ kind: "transfer", from, to }) : sameAccountProblem(fromAccountId, toAccountId);
}

function lockOf(draft: Draft): CurrencyLock | null {
  const account = accountOf(draft, draft.payment.accountId);
  return draft.kind === "transfer" || !account ? null : currencyLock(draft.kind, account);
}

function transferMode(draft: Draft) {
  const rule = transferRule(draft);
  return rule?.ok ? rule.mode : rule === null ? "transfer" : null;
}

function amountCurrency(draft: Draft): Currency {
  if (draft.kind !== "transfer") return lockOf(draft)?.currency ?? draft.currency;
  return transferMode(draft) === "moved" ? (accountOf(draft, draft.transfer.fromAccountId)!.currency as Currency) : HOME_CURRENCY;
}

function categorizedMode(draft: Draft, currency: Currency) {
  const account = accountOf(draft, draft.payment.accountId);
  if (draft.kind === "transfer" || !account) return null;
  const rule = entryRule({ kind: draft.kind, account, method: draft.kind === "expense" ? draft.payment.method : null, currency });
  return rule.ok ? rule.mode : null;
}

const FOREIGN_SAMPLE = CURRENCIES.find((c) => c.code !== HOME_CURRENCY)!.code;

function exchangeOf(draft: Draft): { from: Currency; to: Currency } | null {
  if (draft.kind !== "transfer") return null;
  const rule = transferRule(draft);
  if (!rule || !rule.ok || rule.mode !== "exchange" || !rule.second) return null;
  return { from: rule.currency, to: rule.second.currency };
}

function activeSide(draft: Draft): Side {
  const twoAmounts = exchangeOf(draft) !== null || categorizedMode(draft, amountCurrency(draft)) === "paid";
  return twoAmounts ? draft.side : "from";
}

const showAmount = (shown: number | null, expr: string) =>
  shown === null ? (expr ? "…" : "0") : `${shown < 0 ? "−" : ""}${formatAmount(Math.abs(shown))}`;

function fxCostValue(amount: number, cost: FxState | null | undefined, market: number | null | undefined, inflow: boolean): FxCostValue {
  if (cost === undefined) return { rate: undefined, isEstimate: false, homeAmount: undefined };
  if (cost === null) return { rate: null, isEstimate: false, homeAmount: null };
  const atCost = valueAtCost(inflow ? amount : -amount, cost);
  if (atCost) return { rate: atCost.rate, isEstimate: false, homeAmount: Math.abs(atCost.amount) };
  return { rate: market, isEstimate: true, homeAmount: market == null ? market : estimate(amount, market) };
}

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

export type AmountsView =
  | { type: "blocked"; message: string }
  | { type: "two"; boxes: [AmountBoxView, AmountBoxView]; small: boolean }
  | { type: "one"; value: string; caption: string; estimate: string; problem: string | null; empty: boolean; foreign: boolean };

export type DraftView = {
  categories: Category[];
  category: Category | undefined;
  currency: Currency;
  currencyFixed: boolean;
  lock: CurrencyLock | null;
  epayFromHome: boolean;
  paidAtHome: boolean;
  amounts: AmountsView;
  rateCaption: string | null;
  paymentLabel: string | null;
  tagNames: string;
  canSave: boolean;
  fxRateRequest: { currency: Currency; date: string } | null;
  fxCostRequest: { accountId: number; date: string; txId?: string } | null;
};

function paymentLabel(draft: Draft): string | null {
  if (draft.kind === "transfer") return null;
  const account = accountOf(draft, draft.payment.accountId);
  if (!account) return "付款";
  if (draft.kind === "income") return `存入 ${account.name}`;
  return account.isCash ? account.name : `${account.name}・${PAYMENT_METHOD_LABELS[draft.payment.method]}`;
}

function derive(draft: Draft) {
  const { kind, date, editing, transfer } = draft;
  const isTransfer = kind === "transfer";
  const categories = isTransfer ? [] : categoryChoices(draft.bootstrap, kind, editing);
  const category = categories.find((c) => c.id === draft.categoryId);
  const lock = lockOf(draft);
  const exchange = exchangeOf(draft);
  const currency = amountCurrency(draft);
  const moved = isTransfer && currency !== HOME_CURRENCY;
  const fxCostPriced = lock?.fixed === true || moved;
  const foreign = currency !== HOME_CURRENCY;
  const paidAtHome = categorizedMode(draft, currency) === "paid";
  const twoAmounts = exchange !== null || paidAtHome;
  const side = activeSide(draft);
  const decimals = decimalsOf(exchange ? exchange.from : currency);
  const toDecimals = decimalsOf(exchange ? exchange.to : HOME_CURRENCY);
  const { amount, problem } = entryAmount(draft.entry, decimals);
  const { amount: toAmount, problem: toProblem } = entryAmount(draft.toEntry, toDecimals);

  const rate = foreign && draft.fxRate?.currency === currency && draft.fxRate.date === date ? draft.fxRate.rate : undefined;
  const fxCostAccount = moved ? transfer.fromAccountId : fxCostPriced ? draft.payment.accountId : undefined;
  const cost =
    fxCostAccount !== undefined && draft.fxCost?.accountId === fxCostAccount && draft.fxCost.date === date ? draft.fxCost.cost : undefined;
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
  const showLast = entry.expr === "" && entry.last !== null;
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
    amounts = { type: "two", boxes, small: boxes.some((b) => b.value.length > 7) };
  } else {
    amounts = {
      type: "one",
      value: showAmount(shown, entry.expr),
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
    canSave: d.canSave,
    fxRateRequest: d.foreign ? { currency: d.currency, date: draft.date } : null,
    fxCostRequest:
      d.fxCostAccount === undefined
        ? null
        : { accountId: d.fxCostAccount, date: draft.date, ...(draft.editing ? { txId: draft.editing.id } : {}) },
  };
}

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
      const amount = rate === null ? 0 : estimate(body.amount, rate);
      return { ...common, amount, exchange: null, foreign: { currency, amount: body.amount, rate }, fxGainLoss: null };
    }
    const from = { currency: currencyOf(body.fromAccountId), amount: body.amount };
    const to = { currency: currencyOf(body.toAccountId), amount: body.toAmount };
    const [home, foreign] = from.currency === HOME_CURRENCY ? [from, to] : [to, from];
    return { ...common, amount: home.amount, exchange: { from, to, rate: home.amount / foreign.amount }, foreign: null, fxGainLoss: null };
  }
  if (!category) throw new Error("支出和收入的預覽需要小類");
  if (body.paymentAccountId === null) throw new Error("預覽需要付款帳戶");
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
      ?
        { kind, ...common, item: draft.item.trim(), ...transfer, toAmount: d.exchange ? d.toAmount : null }
      : {
          kind,
          ...common,
          item: draft.item.trim() || d.category!.name,
          categoryId: d.category!.id,
          paymentAccountId: draft.payment.accountId,
          paymentMethod: kind === "expense" ? draft.payment.method : null,
          currency: d.currency,
          homeAmount: d.paidAtHome ? d.toAmount : null,
        };
  const body = { id: editing?.id ?? id, ...fields } as NewTransaction;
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
