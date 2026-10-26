/**
 * 記帳規則：一筆交易能不能這樣記、台幣金額怎麼來。記帳頁和 Worker 共用這份規則，兩邊不能記的訊息也相同。
 * 帳戶有沒有封存、小類對不對要查 D1 或看編輯中的原交易，留在呼叫端。
 */
import { type Currency, HOME_CURRENCY } from "./currency";
import { allowedMethods, methodRule, PAYMENT_METHOD_LABELS, type PaymentMethod } from "./payment";
import type { CategoryKind } from "./transaction-kinds";

/** 已經查好的付款帳戶。 */
export type AccountSummary = { id: number; name: string; currency: string; isCash: boolean };

export type CategorizedInput = {
  kind: CategoryKind;
  /** 支出的付款帳戶、收入的存入帳戶。 */
  account: AccountSummary;
  /** 只有支出有付款方式；收入是 null。 */
  method: PaymentMethod | null;
  currency: Currency;
};

/** 轉帳：轉出和轉入帳戶決定幣別，沒有付款方式。 */
export type TransferInput = { kind: "transfer"; from: AccountSummary; to: AccountSummary };

export type EntryInput = CategorizedInput | TransferInput;

/** 支出、收入的台幣金額怎麼來。 */
export type CategorizedMode =
  /** 台幣交易：輸入的就是台幣金額。 */
  | "home"
  /** GLOSSARY「估算金額」：台幣銀行帳戶付或收外幣，依交易日匯率換算。 */
  | "estimate"
  /** GLOSSARY「電子支付」：從台幣銀行帳戶用電子支付付外幣，照 App 顯示的實際台幣金額記。 */
  | "paid"
  /** GLOSSARY「換匯成本」：記在外幣帳戶上，依換匯成本換算。 */
  | "fxCost";

/** 轉帳的種類。 */
export type TransferMode =
  /** 台幣帳戶之間的轉帳。 */
  | "transfer"
  /** 同幣別外幣帳戶之間的轉帳（ADR-0007）：金額是原幣，台幣金額依換匯成本換算，換匯成本不變。 */
  | "moved"
  /** GLOSSARY「兌換」：幣別不同的兩個付款帳戶之間，兩邊的金額都照實際成交的數字記。 */
  | "exchange";

export type EntryMode = CategorizedMode | TransferMode;

/** 幣別不能自由選：只能是 currency。fixed 是外幣帳戶，幣別固定成帳戶的幣別。 */
export type CurrencyLock = { currency: Currency; reason: string; fixed: boolean };

/** 第二個金額框：兌換換到的金額，或電子支付付外幣的實際台幣金額。 */
export type SecondAmount = { currency: Currency; decimals: number };

export type EntryAllowed = {
  ok: true;
  mode: EntryMode;
  /** 幣別不能自由選時的規則；可以自由選或是轉帳時是 null。 */
  lock: CurrencyLock | null;
  /** 第一個金額框的幣別；轉帳是轉出帳戶的幣別。 */
  currency: Currency;
  decimals: number;
  second: SecondAmount | null;
};

/** 不能記的原因；Worker 把 code 當成 API 的錯誤碼（400）。 */
export type EntryProblemCode =
  | "CURRENCY_LOCKED"
  | "CURRENCY_MISMATCH"
  | "FOREIGN_CURRENCY_NOT_ALLOWED"
  | "SAME_ACCOUNT"
  | "INVALID_PAYMENT_METHOD";

export type EntryProblem = { ok: false; code: EntryProblemCode; message: string };

export type EntryRule = EntryAllowed | EntryProblem;

const problem = (code: EntryProblemCode, message: string): EntryProblem => ({ ok: false, code, message });

/** 金額框的小數位：台幣是整數，外幣最多兩位小數。 */
export const decimalsOf = (currency: string): number => (currency === HOME_CURRENCY ? 0 : 2);

/** 金額合不合小數位：0 位時必須是整數。外幣的兩位小數由呼叫端的欄位檢查負責（浮點誤差要容許）。 */
export const fitsDecimals = (amount: number, decimals: number): boolean => decimals > 0 || Number.isSafeInteger(amount);

/**
 * 幣別的規則；可以自由選時是 null。外幣帳戶的幣別固定是帳戶的幣別；台幣現金帳戶只能記台幣；
 * 台幣銀行帳戶可以記外幣。原因依付款或存入帳戶寫。
 */
export function currencyLock(kind: CategoryKind, account: AccountSummary): CurrencyLock | null {
  const role = kind === "income" ? "存入帳戶" : "付款帳戶";
  if (account.currency !== HOME_CURRENCY) {
    const currency = account.currency as Currency;
    return { currency, reason: `${role}是${account.name}，幣別固定為 ${currency}`, fixed: true };
  }
  if (account.isCash) return { currency: HOME_CURRENCY, reason: `${role}是${account.name}，只能記台幣`, fixed: false };
  return null;
}

/** 可以記時的輸出：金額框的幣別和小數位；second 是第二個金額框的幣別。 */
const allowed = (mode: EntryMode, lock: CurrencyLock | null, currency: Currency, second: Currency | null): EntryAllowed => ({
  ok: true,
  mode,
  lock,
  currency,
  decimals: decimalsOf(currency),
  second: second === null ? null : { currency: second, decimals: decimalsOf(second) },
});

/** 支出、收入：付款方式要合帳戶的規則（先檢查），幣別要合帳戶的幣別規則。 */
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

/** 轉出和轉入是同一個帳戶時不能轉帳。只看 id，帳戶還沒查好（或查不到）時就能先擋下。 */
export const sameAccountProblem = (fromId: number, toId: number): EntryProblem | null =>
  fromId === toId ? problem("SAME_ACCOUNT", "轉出和轉入不能是同一個帳戶") : null;

/**
 * 轉帳：轉出和轉入必須是兩個不同的帳戶。幣別相同時是轉帳（外幣是同幣別外幣帳戶之間的轉帳），
 * 不同時是兌換，其中一邊必須是台幣；不同外幣之間不能直接兌換。
 */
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

/** 這筆交易能不能這樣記：可以時回傳模式、鎖定的幣別和金額框，不能時回傳原因代碼和訊息。 */
export const entryRule = (input: EntryInput): EntryRule =>
  input.kind === "transfer" ? transferRule(input) : categorizedRule(input);
