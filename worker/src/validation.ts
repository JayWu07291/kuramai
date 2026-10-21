import { validationError } from "./errors";
import type { NewExpense } from "./transactions";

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

export function parseNewTransaction(body: unknown): NewExpense {
  if (!isRecord(body)) throw validationError("請求內容必須是 JSON 物件");
  const { id, kind, date, item, note, categoryId, amount, source = "web" } = body;

  if (typeof id !== "string" || !UUID.test(id)) throw validationError("id 必須是 UUID");
  if (kind !== "expense") throw validationError("目前只支援支出");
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
  if (source !== "mobile" && source !== "web") throw validationError("來源必須是 mobile 或 web");

  return {
    id: id.toLowerCase(),
    kind,
    date,
    item: item.trim(),
    note: typeof note === "string" && note.trim() !== "" ? note.trim() : null,
    categoryId,
    amount,
    source,
  };
}

/** YYYY-MM 格式的月份。 */
export function parseMonth(query: Record<string, string | string[] | undefined>): { month: string } {
  const { month } = query;
  if (typeof month !== "string" || !/^\d{4}-(0[1-9]|1[0-2])$/.test(month)) {
    throw validationError("month 必須是 YYYY-MM 格式");
  }
  return { month };
}
