const pad = (n: number) => String(n).padStart(2, "0");

export const toDateString = (d: Date) => `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;

export const parseDate = (date: string) => new Date(`${date}T00:00:00`);

export const today = () => toDateString(new Date());

export const monthOf = (date: string) => date.slice(0, 7);

export const shiftMonth = (month: string, delta: number) => {
  const [y, m] = month.split("-").map(Number);
  const d = new Date(y, m - 1 + delta, 1);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}`;
};

export const formatMonth = (month: string) => {
  const [y, m] = month.split("-");
  return `${y} 年 ${Number(m)} 月`;
};

export const formatDate = (date: string) => {
  const [, m, d] = date.split("-");
  const weekday = "日一二三四五六"[parseDate(date).getDay()];
  return `${Number(m)}/${Number(d)} 星期${weekday}`;
};

export const shiftDay = (date: string, delta: number) => {
  const d = parseDate(date);
  d.setDate(d.getDate() + delta);
  return toDateString(d);
};

export const formatDay = (date: string, todayDate = today()) =>
  `${date === todayDate ? "今天 " : ""}${formatDate(date)}`;
