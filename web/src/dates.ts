const pad = (n: number) => String(n).padStart(2, "0");

/** 本機時區的今天，YYYY-MM-DD。 */
export const today = () => {
  const d = new Date();
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
};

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
  const weekday = "日一二三四五六"[new Date(`${date}T00:00:00`).getDay()];
  return `${Number(m)}/${Number(d)} 星期${weekday}`;
};
