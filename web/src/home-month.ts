type Url = Pick<URL, "pathname" | "search" | "hash">;

const MONTH = /^\d{4}-(0[1-9]|1[0-2])$/;

export function monthFromUrl(url: Url, fallback: string) {
  const month = new URLSearchParams(url.search).get("month");
  return month && MONTH.test(month) ? month : fallback;
}

export function urlWithMonth(url: Url, month: string) {
  const params = new URLSearchParams(url.search);
  params.set("month", month);
  return `${url.pathname}?${params}${url.hash}`;
}
