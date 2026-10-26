// 首頁顯示的月份放在網址（/?month=2026-09），不只放在元件的 state：
// 從其他頁面 history.back() 回來，或重新登入後由 loginUrl 的 next 帶回來，首頁重新掛載時才回得到原本的月份（issue 109）。

type Url = Pick<URL, "pathname" | "search" | "hash">;

const MONTH = /^\d{4}-(0[1-9]|1[0-2])$/;

/** 網址上的月份，YYYY-MM；沒帶或格式不對時用 fallback（當月）。 */
export function monthFromUrl(url: Url, fallback: string) {
  const month = new URLSearchParams(url.search).get("month");
  return month && MONTH.test(month) ? month : fallback;
}

/** 換上 month 的網址（路徑、查詢參數和 hash），給 history.replaceState 用；其他查詢參數和 hash 照舊。 */
export function urlWithMonth(url: Url, month: string) {
  const params = new URLSearchParams(url.search);
  params.set("month", month);
  return `${url.pathname}?${params}${url.hash}`;
}
