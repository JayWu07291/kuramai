const pad = (n: number) => String(n).padStart(2, "0");

/** 本機時區的日期，YYYY-MM-DD。 */
export const toDateString = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;

/** YYYY-MM-DD 當成本機時區的那一天。 */
export const parseDate = (date: string) => new Date(`${date}T00:00:00`);

/** 本機時區的今天，YYYY-MM-DD。 */
export const today = () => toDateString(new Date());

export const monthOf = (date: string) => date.slice(0, 7);

/** 往前（負數）或往後移動幾個月，YYYY-MM。 */
export const shiftMonth = (month: string, delta: number) => {
  const [y, m] = month.split("-").map(Number);
  const d = new Date(y, m - 1 + delta, 1);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}`;
};

export const formatMonth = (month: string) => {
  const [y, m] = month.split("-");
  return `${y} 年 ${Number(m)} 月`;
};

/** 「10/22 星期四」：帳本紙的日期寫法，不用括號。 */
export const formatDate = (date: string) => {
  const [, m, d] = date.split("-");
  const weekday = "日一二三四五六"[parseDate(date).getDay()];
  return `${Number(m)}/${Number(d)} 星期${weekday}`;
};

/** 往前（負數）或往後移動幾天，YYYY-MM-DD。 */
export const shiftDay = (date: string, delta: number) => {
  const d = parseDate(date);
  d.setDate(d.getDate() + delta);
  return toDateString(d);
};

/** 記帳頁的交易日：「今天 10/22 星期四」，不是今天就只寫「10/21 星期三」。 */
export const formatDay = (date: string, todayDate = today()) =>
  `${date === todayDate ? "今天 " : ""}${formatDate(date)}`;
