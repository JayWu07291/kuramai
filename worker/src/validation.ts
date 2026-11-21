import type { CashCountInput, RecountInput } from "./cash-count";
import { type CategoryPatch, fixedGroup, type NewCategory } from "./categories";
import { isCategoryIcon } from "./category-style";
import { type Currency, HOME_CURRENCY, isCurrency } from "./currency";
import { validationError } from "./errors";
import { isPaymentMethod } from "./payment";
import type { NewPaymentAccount, OpeningBalanceInput, PaymentAccountPatch } from "./payment-accounts";
import type { ItemPreference } from "./suggestions";
import { REQUIRED, resolveFields } from "./transaction-fields";
import type { NewTransaction, Source, TransactionFields, TransactionPatch } from "./transactions";

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const DATE = /^(\d{4})-(\d{2})-(\d{2})$/;

const isRecord = (v: unknown): v is Record<string, unknown> =>
  typeof v === "object" && v !== null && !Array.isArray(v);

export function isDate(v: unknown): v is string {
  if (typeof v !== "string") return false;
  const m = DATE.exec(v);
  if (!m) return false;
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])));
  return d.toISOString().slice(0, 10) === v;
}

const isInteger = (v: unknown): v is number => typeof v === "number" && Number.isSafeInteger(v);

const hasCents = (v: number) => Math.abs(v * 100 - Math.round(v * 100)) < 1e-6;

const isMoney = (v: unknown): v is number =>
  typeof v === "number" && Number.isSafeInteger(Math.round(v * 100)) && hasCents(v);

const FIELDS: { [K in keyof TransactionFields]: (v: unknown) => TransactionFields[K] } = {
  kind: (v) => {
    if (v !== "expense" && v !== "income" && v !== "transfer") {
      throw validationError(REQUIRED.kind);
    }
    return v;
  },
  date: (v) => {
    if (!isDate(v)) throw validationError(REQUIRED.date);
    return v;
  },
  item: (v) => {
    if (typeof v !== "string") throw validationError(REQUIRED.item);
    return v.trim();
  },
  note: (v) => {
    if (v !== null && typeof v !== "string") throw validationError("備註必須是字串");
    return typeof v === "string" && v.trim() !== "" ? v.trim() : null;
  },
  categoryId: (v) => {
    if (!isInteger(v)) throw validationError(REQUIRED.categoryId);
    return v;
  },
  amount: (v) => {
    if (!isMoney(v) || !(v > 0)) throw validationError(REQUIRED.amount);
    return v;
  },
  toAmount: (v) => {
    if (v !== null && (!isMoney(v) || !(v > 0))) throw validationError("換到的金額必須是大於 0 的數字，外幣最多兩位小數");
    return v;
  },
  paymentAccountId: (v) => {
    if (v !== null && !isInteger(v)) throw validationError("付款帳戶必須是付款帳戶的 id");
    return v;
  },
  paymentMethod: (v) => {
    if (v !== null && !isPaymentMethod(v)) {
      throw validationError("付款方式只有現金（cash）、刷卡（card）、轉帳（transfer）、電子支付（epay）");
    }
    return v;
  },
  homeAmount: (v) => {
    if (v !== null && (!isInteger(v) || !(v > 0))) throw validationError("實際台幣金額必須是大於 0 的整數");
    return v;
  },
  currency: (v) => {
    if (!isCurrency(v)) throw validationError("不支援這個幣別");
    return v;
  },
  tagIds: (v) => {
    if (!Array.isArray(v) || !v.every(isInteger)) throw validationError("標籤必須是標籤 id 的陣列");
    return [...new Set(v)];
  },
  fromAccountId: (v) => {
    if (!isInteger(v)) throw validationError(REQUIRED.fromAccountId);
    return v;
  },
  toAccountId: (v) => {
    if (!isInteger(v)) throw validationError(REQUIRED.toAccountId);
    return v;
  },
};

function parseSource(v: unknown): Source {
  if (v !== "mobile" && v !== "web") throw validationError("來源必須是 mobile 或 web");
  return v;
}

function parseProvidedFields(body: Record<string, unknown>): Partial<TransactionFields> {
  const provided: Partial<TransactionFields> = {};
  for (const key of Object.keys(FIELDS) as (keyof TransactionFields)[]) {
    if (body[key] !== undefined) Object.assign(provided, { [key]: FIELDS[key](body[key]) });
  }
  return provided;
}

export function parseNewTransaction(body: unknown): NewTransaction {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const { id, source = "web" } = body;
  if (typeof id !== "string" || !UUID.test(id)) throw validationError("id 必須是 UUID");
  return { id: id.toLowerCase(), source: parseSource(source), ...resolveFields(parseProvidedFields(body), null) };
}

export function parseTransactionPatch(body: unknown): TransactionPatch {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const { version, source = "web" } = body;
  if (!isInteger(version) || version < 1) throw validationError("必須帶目前的 version");
  return { version, source: parseSource(source), ...parseProvidedFields(body) };
}

export function parseTransactionDelete(body: unknown): { version: number; source: Source } {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const { version, source = "web" } = body;
  if (!isInteger(version) || version < 1) throw validationError("必須帶目前的 version");
  return { version, source: parseSource(source) };
}

const TAG_NAME_MAX = 30;

export function parseNewTag(body: unknown): { name: string } {
  if (!isRecord(body) || typeof body.name !== "string") throw validationError("標籤名稱必須是字串");
  const name = body.name.trim();
  if (name === "") throw validationError("標籤名稱不能是空白");
  if ([...name].length > TAG_NAME_MAX) throw validationError(`標籤名稱最多 ${TAG_NAME_MAX} 個字`);
  return { name };
}

export function parseMonth(query: Record<string, string | string[] | undefined>): { month: string } {
  const { month } = query;
  if (typeof month !== "string" || !/^\d{4}-(0[1-9]|1[0-2])$/.test(month)) {
    throw validationError("month 必須是 YYYY-MM 格式");
  }
  return { month };
}

export function parseSuggestionQuery(query: Record<string, string | string[] | undefined>): { category: number } {
  const { category } = query;
  if (typeof category !== "string" || !/^\d+$/.test(category)) throw validationError("category 必須是小類的 id");
  return { category: Number(category) };
}

export function parseItemPreference(body: unknown): ItemPreference {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const { categoryId, item, hidden } = body;
  if (typeof categoryId !== "number" || !Number.isSafeInteger(categoryId)) throw validationError("必須選擇小類");
  if (typeof item !== "string" || item.trim() === "") throw validationError("品項不能是空白");
  if (typeof hidden !== "boolean") throw validationError("hidden 必須是 true 或 false");
  return { categoryId, item: item.trim(), hidden };
}

const ACCOUNT_NAME_MAX = 30;

function parseAccountName(v: unknown): string {
  if (typeof v !== "string") throw validationError("付款帳戶名稱必須是字串");
  const name = v.trim();
  if (name === "") throw validationError("付款帳戶名稱不能是空白");
  if ([...name].length > ACCOUNT_NAME_MAX) throw validationError(`付款帳戶名稱最多 ${ACCOUNT_NAME_MAX} 個字`);
  return name;
}

export function parseNewPaymentAccount(body: unknown): NewPaymentAccount {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const { name, isCash = false, currency = HOME_CURRENCY } = body;
  if (typeof isCash !== "boolean") throw validationError("isCash 必須是 true 或 false");
  if (!isCurrency(currency)) throw validationError("不支援這個幣別");
  return { name: parseAccountName(name), isCash, currency };
}

const CATEGORY_NAME_MAX = 12;

function parseCategoryName(v: unknown): string {
  if (typeof v !== "string") throw validationError("小類名稱必須是字串");
  const name = v.trim();
  if (name === "") throw validationError("小類名稱不能是空白");
  if ([...name].length > CATEGORY_NAME_MAX) throw validationError(`小類名稱最多 ${CATEGORY_NAME_MAX} 個字`);
  return name;
}

const CATEGORY_FIELDS = {
  name: parseCategoryName,
  parentId: (v: unknown) => {
    if (!isInteger(v)) throw validationError("parentId 必須是大類的 id");
    return v;
  },
  icon: (v: unknown) => {
    if (!isCategoryIcon(v)) throw validationError("圖示必須是分類管理裡的其中一個");
    return v;
  },
  color: (v: unknown) => {
    if (typeof v !== "string" || !/^#[0-9a-f]{6}$/i.test(v)) throw validationError("顏色必須是 #rrggbb 格式");
    return v.toLowerCase();
  },
};

export function parseNewAccount(body: unknown): ({ type?: "asset" } & NewPaymentAccount) | NewCategory {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const { type = "asset" } = body;
  if (type === "asset") return parseNewPaymentAccount(body);
  if (type !== "expense" && type !== "income") {
    throw validationError("只能新增付款帳戶（asset）、支出小類（expense）或收入小類（income）");
  }
  if (body.parentId === undefined) throw fixedGroup();
  return {
    type,
    parentId: CATEGORY_FIELDS.parentId(body.parentId),
    name: CATEGORY_FIELDS.name(body.name),
    icon: CATEGORY_FIELDS.icon(body.icon),
    color: CATEGORY_FIELDS.color(body.color),
  };
}

function parseArchived(v: unknown): boolean {
  if (typeof v !== "boolean") throw validationError("archived 必須是 true 或 false");
  return v;
}

export function parsePaymentAccountPatch(body: unknown): PaymentAccountPatch {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  if (body.currency !== undefined) throw validationError("付款帳戶的幣別建立後不能修改");
  if (["parentId", "icon", "color"].some((key) => body[key] !== undefined)) {
    throw validationError("付款帳戶只能改名稱和封存");
  }
  const patch: PaymentAccountPatch = {};
  if (body.name !== undefined) patch.name = parseAccountName(body.name);
  if (body.archived !== undefined) patch.archived = parseArchived(body.archived);
  return patch;
}

export function parseCategoryPatch(body: unknown): CategoryPatch {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const patch: CategoryPatch = {};
  for (const key of ["name", "parentId", "icon", "color"] as const) {
    if (body[key] !== undefined) Object.assign(patch, { [key]: CATEGORY_FIELDS[key](body[key]) });
  }
  if (body.archived !== undefined) patch.archived = parseArchived(body.archived);
  return patch;
}

export function parseAccountPatch(body: unknown): PaymentAccountPatch & CategoryPatch {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  return body as PaymentAccountPatch & CategoryPatch;
}

export function parseOpeningBalance(body: unknown): OpeningBalanceInput {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const { amount, origAmount = null, date, source = "web" } = body;
  if (!isInteger(amount)) throw validationError("期初餘額必須是整數");
  if (origAmount !== null && (!isMoney(origAmount) || origAmount < 0)) {
    throw validationError("原幣金額必須是大於等於 0 的數字，最多兩位小數");
  }
  if (!isDate(date)) throw validationError("切換日必須是 YYYY-MM-DD 格式的日期");
  return { amount, origAmount, date, source: parseSource(source) };
}

export function parseCashCount(body: unknown): CashCountInput {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const { actualAmount, date, dryRun = false, source = "web" } = body;
  if (!isMoney(actualAmount) || actualAmount < 0) throw validationError("實際金額必須是大於等於 0 的數字");
  if (!isDate(date)) throw validationError("盤點日必須是 YYYY-MM-DD 格式的日期");
  if (typeof dryRun !== "boolean") throw validationError("dryRun 必須是 true 或 false");
  return { actualAmount, date, dryRun, source: parseSource(source) };
}

export function parseRecount(body: unknown): RecountInput {
  const input = parseCashCount(body);
  const { version } = body as Record<string, unknown>;
  if (!isInteger(version) || version < 1) throw validationError("必須帶目前的 version");
  return { ...input, version };
}

export function parseAccountId(param: Record<string, string | undefined>): { id: number } {
  const { id } = param;
  if (typeof id !== "string" || !/^\d+$/.test(id)) throw validationError("帳戶 id 必須是數字");
  return { id: Number(id) };
}

export function parseFxCostQuery(query: Record<string, string | string[] | undefined>): { date: string; tx: string | null } {
  const { date, tx } = query;
  if (!isDate(date)) throw validationError("date 必須是 YYYY-MM-DD 格式的日期");
  if (tx !== undefined && (typeof tx !== "string" || !UUID.test(tx))) throw validationError("tx 必須是交易的 id");
  return { date, tx: tx === undefined ? null : tx.toLowerCase() };
}

export function parseFxQuery(query: Record<string, string | string[] | undefined>): { currency: Currency; date: string } {
  const { currency, date } = query;
  if (!isCurrency(currency) || currency === HOME_CURRENCY) throw validationError("currency 必須是支援的外幣幣別");
  if (!isDate(date)) throw validationError("date 必須是 YYYY-MM-DD 格式的日期");
  return { currency, date };
}
