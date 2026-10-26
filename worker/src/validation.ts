import type { CashCountInput, RecountInput } from "./cash-count";
import { type CategoryPatch, fixedGroup, type NewCategory } from "./categories";
import { isCategoryIcon } from "./category-style";
import { type Currency, HOME_CURRENCY, isCurrency } from "./currency";
import { validationError } from "./errors";
import { isPaymentMethod } from "./payment";
import type { NewPaymentAccount, OpeningBalanceInput, PaymentAccountPatch } from "./payment-accounts";
import type { ItemPreference } from "./suggestions";
import {
  CATEGORIZED_HAS_NO_TRANSFER, type NewTransaction, type Source, TRANSFER_HAS_NO_CATEGORY, TRANSFER_HAS_NO_CURRENCY,
  type TransactionFields, type TransactionPatch,
} from "./transactions";

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;
const DATE = /^(\d{4})-(\d{2})-(\d{2})$/;

const isRecord = (v: unknown): v is Record<string, unknown> =>
  typeof v === "object" && v !== null && !Array.isArray(v);

/** YYYY-MM-DD，而且是日曆上存在的日期。 */
export function isDate(v: unknown): v is string {
  if (typeof v !== "string") return false;
  const m = DATE.exec(v);
  if (!m) return false;
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])));
  return d.toISOString().slice(0, 10) === v;
}

const isInteger = (v: unknown): v is number => typeof v === "number" && Number.isSafeInteger(v);

/** 最多兩位小數（容許浮點誤差，9.99 × 100 不是剛好 999）。 */
const hasCents = (v: number) => Math.abs(v * 100 - Math.round(v * 100)) < 1e-6;

/** 金額：最多兩位小數的數字。 */
const isMoney = (v: unknown): v is number =>
  typeof v === "number" && Number.isSafeInteger(Math.round(v * 100)) && hasCents(v);

/** 新增和修改共用的欄位檢查：每個欄位檢查後回傳整理過的值。 */
const FIELDS: { [K in keyof TransactionFields]: (v: unknown) => TransactionFields[K] } = {
  kind: (v) => {
    if (v !== "expense" && v !== "income" && v !== "transfer") {
      throw validationError("種類只有支出（expense）、收入（income）、轉帳（transfer）");
    }
    return v;
  },
  date: (v) => {
    if (!isDate(v)) throw validationError("交易日必須是 YYYY-MM-DD 格式的日期");
    return v;
  },
  item: (v) => {
    if (typeof v !== "string") throw validationError("品項必須是字串");
    return v.trim();
  },
  note: (v) => {
    if (v !== null && typeof v !== "string") throw validationError("備註必須是字串");
    return typeof v === "string" && v.trim() !== "" ? v.trim() : null;
  },
  categoryId: (v) => {
    if (!isInteger(v)) throw validationError("必須選擇小類");
    return v;
  },
  // 外幣金額可以有兩位小數；台幣金額必須是整數，寫入前依幣別再檢查（prepareWrite）。
  amount: (v) => {
    if (!isMoney(v) || !(v > 0)) throw validationError("金額必須是大於 0 的數字，外幣最多兩位小數");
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
    if (!isInteger(v)) throw validationError("必須選擇轉出帳戶");
    return v;
  },
  toAccountId: (v) => {
    if (!isInteger(v)) throw validationError("必須選擇轉入帳戶");
    return v;
  },
};

function parseSource(v: unknown): Source {
  if (v !== "mobile" && v !== "web") throw validationError("來源必須是 mobile 或 web");
  return v;
}

export function parseNewTransaction(body: unknown): NewTransaction {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const {
    id, kind, date, item, note = null, categoryId, amount,
    paymentAccountId = null, paymentMethod = null, fromAccountId, toAccountId, toAmount, tagIds = [], source = "web",
    currency, homeAmount = null,
  } = body;

  if (typeof id !== "string" || !UUID.test(id)) throw validationError("id 必須是 UUID");
  const common = {
    id: id.toLowerCase(),
    date: FIELDS.date(date),
    item: FIELDS.item(item),
    note: FIELDS.note(note),
    amount: FIELDS.amount(amount),
    tagIds: FIELDS.tagIds(tagIds),
    source: parseSource(source),
  };
  const checkedKind = FIELDS.kind(kind);
  if (checkedKind === "transfer") {
    if (categoryId !== undefined || paymentAccountId !== null || paymentMethod !== null || homeAmount !== null) {
      throw validationError(TRANSFER_HAS_NO_CATEGORY);
    }
    if (currency !== undefined) throw validationError(TRANSFER_HAS_NO_CURRENCY);
    return {
      kind: checkedKind,
      ...common,
      fromAccountId: FIELDS.fromAccountId(fromAccountId),
      toAccountId: FIELDS.toAccountId(toAccountId),
      toAmount: toAmount === undefined ? null : FIELDS.toAmount(toAmount),
    };
  }
  if (fromAccountId !== undefined || toAccountId !== undefined || toAmount !== undefined) {
    throw validationError(CATEGORIZED_HAS_NO_TRANSFER);
  }
  if (checkedKind === "income" && paymentMethod !== null) throw validationError("收入沒有付款方式");
  return {
    kind: checkedKind,
    ...common,
    categoryId: FIELDS.categoryId(categoryId),
    paymentAccountId: FIELDS.paymentAccountId(paymentAccountId),
    paymentMethod: FIELDS.paymentMethod(paymentMethod),
    currency: currency === undefined ? HOME_CURRENCY : FIELDS.currency(currency),
    homeAmount: FIELDS.homeAmount(homeAmount),
  };
}

/** 必須帶 version；只檢查有帶的欄位，沒帶的維持原本的值。 */
export function parseTransactionPatch(body: unknown): TransactionPatch {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const { version, source = "web" } = body;
  if (!isInteger(version) || version < 1) throw validationError("必須帶目前的 version");

  const patch: TransactionPatch = { version, source: parseSource(source) };
  for (const key of Object.keys(FIELDS) as (keyof TransactionFields)[]) {
    if (body[key] !== undefined) Object.assign(patch, { [key]: FIELDS[key](body[key]) });
  }
  return patch;
}

/** 刪除也必須帶 version。 */
export function parseTransactionDelete(body: unknown): { version: number; source: Source } {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const { version, source = "web" } = body;
  if (!isInteger(version) || version < 1) throw validationError("必須帶目前的 version");
  return { version, source: parseSource(source) };
}

const TAG_NAME_MAX = 30;

/** 新增標籤：名稱去掉前後空白後不能是空的，最多 30 個字。 */
export function parseNewTag(body: unknown): { name: string } {
  if (!isRecord(body) || typeof body.name !== "string") throw validationError("標籤名稱必須是字串");
  const name = body.name.trim();
  if (name === "") throw validationError("標籤名稱不能是空白");
  if ([...name].length > TAG_NAME_MAX) throw validationError(`標籤名稱最多 ${TAG_NAME_MAX} 個字`);
  return { name };
}

/** YYYY-MM 格式的月份。 */
export function parseMonth(query: Record<string, string | string[] | undefined>): { month: string } {
  const { month } = query;
  if (typeof month !== "string" || !/^\d{4}-(0[1-9]|1[0-2])$/.test(month)) {
    throw validationError("month 必須是 YYYY-MM 格式");
  }
  return { month };
}

/** 常用品項的查詢：category 是小類的 id。 */
export function parseSuggestionQuery(query: Record<string, string | string[] | undefined>): { category: number } {
  const { category } = query;
  if (typeof category !== "string" || !/^\d+$/.test(category)) throw validationError("category 必須是小類的 id");
  return { category: Number(category) };
}

/** 品項偏好：哪個小類底下的哪個品項、要不要隱藏。品項去掉前後空白後不能是空的。 */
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

/** 新增付款帳戶：預設是台幣的銀行帳戶。銀行帳戶和現金帳戶都可以是外幣（GLOSSARY「外幣帳戶」）。 */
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
  // 記帳頁的圖示格是 4 欄，名稱太長會擠成好幾行。
  if ([...name].length > CATEGORY_NAME_MAX) throw validationError(`小類名稱最多 ${CATEGORY_NAME_MAX} 個字`);
  return name;
}

/** 小類欄位的檢查：每個欄位檢查後回傳整理過的值。 */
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

/**
 * 新增帳戶：type 是 expense 或 income 時新增小類，沒帶時新增付款帳戶。
 * 大類是固定的：沒有 parentId 的支出或收入帳戶就是大類，不能新增。
 */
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

/** 改名或封存付款帳戶：只檢查有帶的欄位。 */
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

/** 修改支出或收入小類：只檢查有帶的欄位。 */
export function parseCategoryPatch(body: unknown): CategoryPatch {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const patch: CategoryPatch = {};
  for (const key of ["name", "parentId", "icon", "color"] as const) {
    if (body[key] !== undefined) Object.assign(patch, { [key]: CATEGORY_FIELDS[key](body[key]) });
  }
  if (body.archived !== undefined) patch.archived = parseArchived(body.archived);
  return patch;
}

/**
 * PATCH /api/accounts/:id 的內容：付款帳戶和小類共用這個路徑，要看帳戶的種類才知道哪些欄位能改。
 * 這裡先留著原始內容，由 parsePaymentAccountPatch 或 parseCategoryPatch 檢查。
 */
export function parseAccountPatch(body: unknown): PaymentAccountPatch & CategoryPatch {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  return body as PaymentAccountPatch & CategoryPatch;
}

/**
 * 期初餘額：台幣金額是整數，可以是 0 或負數；date 是切換日。外幣帳戶另外帶原幣金額 origAmount
 * （最多兩位小數，不能是負的），amount 是它的台幣成本；帳戶是不是外幣帳戶由 setOpeningBalance 檢查。
 */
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
  // 外幣現金可以有兩位小數；台幣帳戶必須是整數，由 countCash 依帳戶的幣別再檢查。
  if (!isMoney(actualAmount) || actualAmount < 0) throw validationError("實際金額必須是大於等於 0 的數字");
  if (!isDate(date)) throw validationError("盤點日必須是 YYYY-MM-DD 格式的日期");
  if (typeof dryRun !== "boolean") throw validationError("dryRun 必須是 true 或 false");
  return { actualAmount, date, dryRun, source: parseSource(source) };
}

/** 修改現金盤點：和新增盤點一樣的欄位，另外帶目前的 version。 */
export function parseRecount(body: unknown): RecountInput {
  const input = parseCashCount(body);
  const { version } = body as Record<string, unknown>;
  if (!isInteger(version) || version < 1) throw validationError("必須帶目前的 version");
  return { ...input, version };
}

/** 路徑上的帳戶 id。 */
export function parseAccountId(param: Record<string, string | undefined>): { id: number } {
  const { id } = param;
  if (typeof id !== "string" || !/^\d+$/.test(id)) throw validationError("帳戶 id 必須是數字");
  return { id: Number(id) };
}

/** 換匯成本查詢：YYYY-MM-DD 的交易日；編輯交易時帶 tx（交易的 id），不算它自己。 */
export function parseFxCostQuery(query: Record<string, string | string[] | undefined>): { date: string; tx: string | null } {
  const { date, tx } = query;
  if (!isDate(date)) throw validationError("date 必須是 YYYY-MM-DD 格式的日期");
  if (tx !== undefined && (typeof tx !== "string" || !UUID.test(tx))) throw validationError("tx 必須是交易的 id");
  return { date, tx: tx === undefined ? null : tx.toLowerCase() };
}

/** 匯率查詢：外幣幣別和 YYYY-MM-DD 的交易日。台幣對台幣不用查。 */
export function parseFxQuery(query: Record<string, string | string[] | undefined>): { currency: Currency; date: string } {
  const { currency, date } = query;
  if (!isCurrency(currency) || currency === HOME_CURRENCY) throw validationError("currency 必須是支援的外幣幣別");
  if (!isDate(date)) throw validationError("date 必須是 YYYY-MM-DD 格式的日期");
  return { currency, date };
}
