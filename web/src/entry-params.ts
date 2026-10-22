// 記帳頁的初始值：全域上次使用的付款帳戶和付款方式，再用網址參數覆蓋。
// 網址參數給 Apple Pay 捷徑用：amount、item、account（名稱或 id）、kind、method。
// 不合法的參數只忽略那一個，不讓整頁壞掉。

import type { Bootstrap, Kind, PaymentAccount, SuggestedPayment, Transaction } from "./api";
import { fitMethod, isPaymentMethod, PAYMENT_METHOD_LABELS, type PaymentMethod } from "../../worker/src/payment";

export type Payment = { accountId: number; method: PaymentMethod };

export type EntryInit = { kind: Kind; expr: string; item: string; payment: Payment };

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
function resolvePayment(bootstrap: Bootstrap, kind: Kind, account?: PaymentAccount, method?: PaymentMethod): Payment {
  const { paymentAccounts: accounts, paymentDefaults: defaults } = bootstrap;
  const chosen = account ?? accounts.find((a) => a.id === defaults[kind].accountId) ?? accounts[0];
  const fallback = chosen.id === defaults.expense.accountId ? defaults.expense.method : null;
  return { accountId: chosen.id, method: fitMethod(chosen.isCash, method ?? fallback) };
}

/** 切換支出、收入時的預設值：全域上次使用的付款帳戶和付款方式。 */
export const defaultPayment = (bootstrap: Bootstrap, kind: Kind) => resolvePayment(bootstrap, kind);

export function initialEntry(search: string, bootstrap: Bootstrap): EntryInit {
  const params = new URLSearchParams(search);
  const kind: Kind = params.get("kind") === "income" ? "income" : "expense";
  const rawMethod = params.get("method");
  const account = findAccount(bootstrap.paymentAccounts, params.get("account"));

  return {
    kind,
    expr: parseAmount(params.get("amount")),
    item: params.get("item")?.trim() ?? "",
    payment: resolvePayment(bootstrap, kind, account, isPaymentMethod(rawMethod) ? rawMethod : undefined),
  };
}

export type EditInit = EntryInit & { categoryId: number; note: string; date: string; tagIds: number[] };

/**
 * 編輯交易時的初始值：帶入交易原本的內容。品項就是小類名時（記帳時沒填）留空，和新增時一樣。
 * 收入沒有付款方式，照帳戶的規則補一個，切回支出時才有值。
 */
export function editEntry(tx: Transaction, bootstrap: Bootstrap): EditInit {
  const account = bootstrap.paymentAccounts.find((a) => a.id === tx.paymentAccount.id);
  return {
    kind: tx.kind,
    expr: String(tx.amount),
    item: tx.item === tx.category.name ? "" : tx.item,
    payment: resolvePayment(bootstrap, tx.kind, account, tx.paymentMethod ?? undefined),
    categoryId: tx.category.id,
    note: tx.note ?? "",
    date: tx.date,
    tagIds: tx.tags.map((t) => t.id),
  };
}

/** 摘要列付款按鈕的文字：現金帳戶只能現金付款，所以只顯示帳戶名稱。 */
export function paymentLabel(accounts: PaymentAccount[], kind: Kind, payment: Payment): string {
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
