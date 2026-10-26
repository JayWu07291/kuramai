// 記帳頁的初始值：全域上次使用的付款帳戶和付款方式，再用網址參數覆蓋。
// 網址參數給 Apple Pay 捷徑用：amount、item、account（名稱或 id）、kind、method。
// 不合法的參數只忽略那一個，不讓整頁壞掉。

import type { Bootstrap, Category, CategoryKind, EntryTransaction, Kind, PaymentAccount, SuggestedPayment } from "./api";
import { CURRENCIES, type Currency, HOME_CURRENCY } from "../../worker/src/currency";
import { entryRule, sameAccountProblem } from "../../worker/src/entry-rules";
import { fitMethod, isPaymentMethod, PAYMENT_METHOD_LABELS, type PaymentMethod } from "../../worker/src/payment";

export type Payment = { accountId: number; method: PaymentMethod };

/** 轉帳的轉出和轉入帳戶。 */
export type Transfer = { fromAccountId: number; toAccountId: number };

/** 轉帳沒有小類（categoryId 是 null）。 */
export type EntryInit = { kind: Kind; expr: string; item: string; payment: Payment; categoryId: number | null };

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

/** 換付款帳戶：付款方式沿用目前的，不合新帳戶的規則時改用帳戶允許的第一個。 */
export function choosePayment(accounts: PaymentAccount[], current: Payment, accountId: number): Payment {
  const account = accounts.find((a) => a.id === accountId);
  if (!account) return current;
  return { accountId, method: fitMethod(account.isCash, current.method) };
}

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
 * 系統小類不列出（它由現金盤點使用）。
 * 編輯舊交易時，交易原本的小類封存了也要選得到，排在最後；editing 是編輯中交易的種類和小類。
 */
export function categoryChoices(
  bootstrap: Bootstrap,
  kind: CategoryKind,
  editing?: { kind: Kind; category: Category },
): Category[] {
  const groups = kind === "income" ? bootstrap.incomeGroups : bootstrap.expenseGroups;
  // sort 是穩定排序，筆數一樣時保留原本的順序。
  const listed = groups.flatMap((g) => g.categories.filter((c) => !c.isSystem)).sort((a, b) => b.uses - a.uses);
  const original = editing?.kind === kind ? editing.category : undefined;
  return original && !listed.some((c) => c.id === original.id) ? [...listed, original] : listed;
}

/** 新增時預設選的小類：圖示格的第一個，也就是最近 90 天最常用的；還沒有任何小類時是 null。 */
export const defaultCategory = (bootstrap: Bootstrap, kind: CategoryKind): number | null =>
  categoryChoices(bootstrap, kind)[0]?.id ?? null;

/** 切換支出、收入時的預設值：全域上次使用的付款帳戶和付款方式。 */
export const defaultPayment = (bootstrap: Bootstrap, kind: CategoryKind) => resolvePayment(bootstrap, kind);

/** 轉帳的預設值：從上次支出的付款帳戶，轉到排序第一個別的帳戶。 */
export function defaultTransfer(bootstrap: Bootstrap): Transfer {
  const { accountId: fromAccountId } = resolvePayment(bootstrap, "expense");
  const to = bootstrap.paymentAccounts.find((a) => a.id !== fromAccountId) ?? bootstrap.paymentAccounts[0];
  return { fromAccountId, toAccountId: to.id };
}

/** 轉帳不能送出的原因（記帳規則的訊息），顯示在帳戶標籤下面；可以送出時是 null。 */
export function transferProblem(accounts: PaymentAccount[], { fromAccountId, toAccountId }: Transfer): string | null {
  const same = sameAccountProblem(fromAccountId, toAccountId);
  if (same) return same.message;
  const from = accounts.find((a) => a.id === fromAccountId);
  const to = accounts.find((a) => a.id === toAccountId);
  if (!from || !to) return null;
  const rule = entryRule({ kind: "transfer", from, to });
  return rule.ok ? null : rule.message;
}

/** 轉帳（不是兌換時）金額框的幣別：轉出帳戶的幣別，同幣別外幣帳戶之間的轉帳金額是原幣。 */
export function transferCurrency(accounts: PaymentAccount[], transfer: Transfer): Currency {
  return (accounts.find((a) => a.id === transfer.fromAccountId)?.currency ?? HOME_CURRENCY) as Currency;
}

/** 兩個帳戶幣別不同時是兌換（GLOSSARY「兌換」），回傳付出和換到的幣別；同幣別的轉帳是 null。 */
export function exchangeCurrencies(accounts: PaymentAccount[], transfer: Transfer): { from: Currency; to: Currency } | null {
  const from = accounts.find((a) => a.id === transfer.fromAccountId);
  const to = accounts.find((a) => a.id === transfer.toAccountId);
  if (!from || !to || from.currency === to.currency) return null;
  return { from: from.currency as Currency, to: to.currency as Currency };
}

/**
 * 從台幣銀行帳戶用電子支付付外幣：App 當下就顯示實際扣的台幣金額（GLOSSARY「電子支付」），
 * 第一列換成原幣和台幣兩個金額框，照實記，不是估算。從外幣帳戶付時依換匯成本，不用輸入。
 */
export function entersHomeAmount(accounts: PaymentAccount[], kind: Kind, payment: Payment, currency: Currency): boolean {
  const account = accounts.find((a) => a.id === payment.accountId);
  if (kind === "transfer" || !account) return false;
  const rule = entryRule({ kind, account, method: kind === "expense" ? payment.method : null, currency });
  return rule.ok && rule.mode === "paid";
}

/** 第一個外幣，代表「任何一個外幣」：照實記的規則不看是哪個外幣。 */
const FOREIGN_SAMPLE = CURRENCIES.find((c) => c.code !== HOME_CURRENCY)!.code;

/** 從台幣銀行帳戶用電子支付付款，選外幣時會照實記：幣別清單說明外幣照實記。 */
export const epaysFromHome = (accounts: PaymentAccount[], kind: Kind, payment: Payment): boolean =>
  entersHomeAmount(accounts, kind, payment, FOREIGN_SAMPLE);

export function initialEntry(search: string, bootstrap: Bootstrap): EntryInit {
  const params = new URLSearchParams(search);
  const kind: CategoryKind = params.get("kind") === "income" ? "income" : "expense";
  const rawMethod = params.get("method");
  const account = findAccount(bootstrap.paymentAccounts, params.get("account"));

  return {
    kind,
    expr: parseAmount(params.get("amount")),
    item: params.get("item")?.trim() ?? "",
    payment: resolvePayment(bootstrap, kind, account, isPaymentMethod(rawMethod) ? rawMethod : undefined),
    categoryId: defaultCategory(bootstrap, kind),
  };
}

/** 付款和轉帳帳戶兩組都有值，畫面的狀態才不必分兩種。 */
export type EditInit = EntryInit & {
  note: string;
  date: string;
  tagIds: number[];
  transfer: Transfer;
  /** 兌換換到的金額；不是兌換時是空字串。兌換的 expr 是付出的金額。 */
  toExpr: string;
  /** 金額的幣別：外幣交易的 expr 是原幣金額。 */
  currency: Currency;
};

/**
 * 編輯交易時的初始值：帶入交易原本的內容。品項就是小類名時（記帳時沒填）留空，和新增時一樣。
 * 收入沒有付款方式，照帳戶的規則補一個，切回支出時才有值。
 */
export function editEntry(tx: EntryTransaction, bootstrap: Bootstrap): EditInit {
  const common = { note: tx.note ?? "", date: tx.date, tagIds: tx.tags.map((t) => t.id) };
  if (tx.kind === "transfer") {
    return {
      ...common,
      expr: String(tx.foreign?.amount ?? tx.exchange?.from.amount ?? tx.amount),
      toExpr: tx.exchange ? String(tx.exchange.to.amount) : "",
      currency: HOME_CURRENCY,
      kind: tx.kind,
      item: tx.item,
      payment: resolvePayment(bootstrap, "expense"),
      categoryId: null,
      transfer: { fromAccountId: tx.fromAccount.id, toAccountId: tx.toAccount.id },
    };
  }
  const account = bootstrap.paymentAccounts.find((a) => a.id === tx.paymentAccount.id);
  return {
    ...common,
    // 外幣交易改的是原幣金額；台幣交易一定有金額。
    expr: String(tx.foreign?.amount ?? tx.amount ?? ""),
    // 電子支付付外幣時，第二個金額框是實際扣的台幣金額。
    toExpr: tx.homeAmount === null ? "" : String(tx.homeAmount),
    currency: tx.foreign?.currency ?? HOME_CURRENCY,
    kind: tx.kind,
    item: tx.item === tx.category.name ? "" : tx.item,
    payment: resolvePayment(bootstrap, tx.kind, account, tx.paymentMethod ?? undefined),
    categoryId: tx.category.id,
    transfer: defaultTransfer(bootstrap),
  };
}

/** 摘要列付款按鈕的文字：現金帳戶只能現金付款，所以只顯示帳戶名稱。 */
export function paymentLabel(accounts: PaymentAccount[], kind: CategoryKind, payment: Payment): string {
  const account = accounts.find((a) => a.id === payment.accountId);
  if (!account) return "付款";
  if (kind === "income") return `存入 ${account.name}`;
  return account.isCash ? account.name : `${account.name}・${PAYMENT_METHOD_LABELS[payment.method]}`;
}

/** 點常用品項時帶入這個品項上次用的付款帳戶和付款方式；收入沒有付款方式，照帳戶的規則補上。 */
export function suggestedPayment(
  accounts: PaymentAccount[],
  current: Payment,
  suggested: SuggestedPayment,
): Payment {
  const account = accounts.find((a) => a.id === suggested.accountId);
  if (!account) return current;
  return { accountId: account.id, method: fitMethod(account.isCash, suggested.method ?? current.method) };
}
