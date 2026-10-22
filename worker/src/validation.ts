import { validationError } from "./errors";
import { isPaymentMethod } from "./payment";
import type { ItemPreference } from "./suggestions";
import type { NewTransaction } from "./transactions";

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

export function parseNewTransaction(body: unknown): NewTransaction {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const {
    id, kind, date, item, note, categoryId, amount,
    paymentAccountId = null, paymentMethod = null, tagIds = [], source = "web",
  } = body;

  if (typeof id !== "string" || !UUID.test(id)) throw validationError("id 必須是 UUID");
  if (kind !== "expense" && kind !== "income") throw validationError("目前只支援支出和收入");
  if (!isDate(date)) throw validationError("交易日必須是 YYYY-MM-DD 格式的日期");
  if (typeof item !== "string") throw validationError("品項必須是字串");
  if (note !== undefined && note !== null && typeof note !== "string") {
    throw validationError("備註必須是字串");
  }
  if (typeof categoryId !== "number" || !Number.isSafeInteger(categoryId)) {
    throw validationError("必須選擇小類");
  }
  if (typeof amount !== "number" || !Number.isSafeInteger(amount) || amount <= 0) {
    throw validationError("金額必須是大於 0 的整數");
  }
  if (paymentAccountId !== null && !(typeof paymentAccountId === "number" && Number.isSafeInteger(paymentAccountId))) {
    throw validationError("付款帳戶必須是付款帳戶的 id");
  }
  if (paymentMethod !== null && !isPaymentMethod(paymentMethod)) {
    throw validationError("付款方式只有現金（cash）、刷卡（card）、轉帳（transfer）");
  }
  if (kind === "income" && paymentMethod !== null) throw validationError("收入沒有付款方式");
  if (!Array.isArray(tagIds) || !tagIds.every((t) => typeof t === "number" && Number.isSafeInteger(t))) {
    throw validationError("標籤必須是標籤 id 的陣列");
  }
  if (source !== "mobile" && source !== "web") throw validationError("來源必須是 mobile 或 web");

  return {
    id: id.toLowerCase(),
    kind,
    date,
    item: item.trim(),
    note: typeof note === "string" && note.trim() !== "" ? note.trim() : null,
    categoryId,
    amount,
    paymentAccountId,
    paymentMethod,
    tagIds: [...new Set(tagIds as number[])],
    source,
  };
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
