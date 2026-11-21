import { type Currency, HOME_CURRENCY } from "./currency";
import { allowedMethods, methodRule, PAYMENT_METHOD_LABELS, type PaymentMethod } from "./payment";
import type { CategoryKind } from "./transaction-kinds";

export type AccountSummary = { id: number; name: string; currency: string; isCash: boolean };

export type CategorizedInput = {
  kind: CategoryKind;
  account: AccountSummary;
  method: PaymentMethod | null;
  currency: Currency;
};

export type TransferInput = { kind: "transfer"; from: AccountSummary; to: AccountSummary };

export type EntryInput = CategorizedInput | TransferInput;

export type CategorizedMode =
  | "home"
  | "estimate"
  | "paid"
  | "fxCost";

export type TransferMode =
  | "transfer"
  | "moved"
  | "exchange";

export type EntryMode = CategorizedMode | TransferMode;

export type CurrencyLock = { currency: Currency; reason: string; fixed: boolean };

export type SecondAmount = { currency: Currency; decimals: number };

export type EntryAllowed = {
  ok: true;
  mode: EntryMode;
  lock: CurrencyLock | null;
  currency: Currency;
  decimals: number;
  second: SecondAmount | null;
};

export type EntryProblemCode =
  | "CURRENCY_LOCKED"
  | "CURRENCY_MISMATCH"
  | "FOREIGN_CURRENCY_NOT_ALLOWED"
  | "SAME_ACCOUNT"
  | "INVALID_PAYMENT_METHOD";

export type EntryProblem = { ok: false; code: EntryProblemCode; message: string };

export type EntryRule = EntryAllowed | EntryProblem;

const problem = (code: EntryProblemCode, message: string): EntryProblem => ({ ok: false, code, message });

export const decimalsOf = (currency: string): number => (currency === HOME_CURRENCY ? 0 : 2);

export const fitsDecimals = (amount: number, decimals: number): boolean => decimals > 0 || Number.isSafeInteger(amount);

export function currencyLock(kind: CategoryKind, account: AccountSummary): CurrencyLock | null {
  const role = kind === "income" ? "存入帳戶" : "付款帳戶";
  if (account.currency !== HOME_CURRENCY) {
    const currency = account.currency as Currency;
    return { currency, reason: `${role}是${account.name}，幣別固定為 ${currency}`, fixed: true };
  }
  if (account.isCash) return { currency: HOME_CURRENCY, reason: `${role}是${account.name}，只能記台幣`, fixed: false };
  return null;
}

const allowed = (mode: EntryMode, lock: CurrencyLock | null, currency: Currency, second: Currency | null): EntryAllowed => ({
  ok: true,
  mode,
  lock,
  currency,
  decimals: decimalsOf(currency),
  second: second === null ? null : { currency: second, decimals: decimalsOf(second) },
});

function categorizedRule({ kind, account, method, currency }: CategorizedInput): EntryRule {
  if (kind === "expense" && method !== null && !allowedMethods(account.isCash).includes(method)) {
    return problem("INVALID_PAYMENT_METHOD", `${methodRule(account.isCash)}，不能用${PAYMENT_METHOD_LABELS[method]}`);
  }
  const lock = currencyLock(kind, account);
  if (lock && currency !== lock.currency) {
    return problem(lock.fixed ? "CURRENCY_LOCKED" : "FOREIGN_CURRENCY_NOT_ALLOWED", lock.reason);
  }
  if (lock?.fixed) return allowed("fxCost", lock, currency, null);
  if (currency === HOME_CURRENCY) return allowed("home", lock, currency, null);
  return kind === "expense" && method === "epay"
    ? allowed("paid", lock, currency, HOME_CURRENCY)
    : allowed("estimate", lock, currency, null);
}

export const sameAccountProblem = (fromId: number, toId: number): EntryProblem | null =>
  fromId === toId ? problem("SAME_ACCOUNT", "轉出和轉入不能是同一個帳戶") : null;

function transferRule({ from, to }: TransferInput): EntryRule {
  const same = sameAccountProblem(from.id, to.id);
  if (same) return same;
  const fromCurrency = from.currency as Currency;
  const toCurrency = to.currency as Currency;
  if (fromCurrency === toCurrency) {
    return allowed(fromCurrency === HOME_CURRENCY ? "transfer" : "moved", null, fromCurrency, null);
  }
  if (fromCurrency !== HOME_CURRENCY && toCurrency !== HOME_CURRENCY) {
    return problem("CURRENCY_MISMATCH", "不同外幣之間不能直接兌換，請經過台幣帳戶");
  }
  return allowed("exchange", null, fromCurrency, toCurrency);
}

export const entryRule = (input: EntryInput): EntryRule =>
  input.kind === "transfer" ? transferRule(input) : categorizedRule(input);
