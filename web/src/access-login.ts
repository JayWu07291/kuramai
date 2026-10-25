/**
 * Cloudflare Access 登入過期（或這個瀏覽器從沒登入過）時，所有請求都會被 302 轉到 `<團隊>.cloudflareaccess.com` 的登入頁。
 * fetch 跟著轉過去會因為跨網域被擋，只看得到 `Failed to fetch`，同步模組也會誤以為離線。
 * 而 service worker 從快取提供頁面，打開 App 不會經過 Access，登入頁永遠不會出現。
 * 所以 API 請求不跟著轉址，收到轉址就整頁導到 `/api/auth/login`：service worker 不攔 `/api/*`，一定會經過 Access。
 */

/** 登入過期。status 是 401：同步模組當成暫時的錯誤，outbox 裡的變更留著，登入回來再送。 */
export class LoginRequired extends Error {
  readonly status = 401;
  constructor() {
    super("登入已過期，正在重新登入");
  }
}

type Here = Pick<Location, "pathname" | "search" | "hash">;

/** 重新登入的網址；登入後由 Worker 轉回 here。 */
export const loginUrl = (here: Here) =>
  `/api/auth/login?next=${encodeURIComponent(here.pathname + here.search + here.hash)}`;

/** 這段時間內導向過就不再導向：登入後仍被轉址（例如 Access 設定有問題）時，不會一直來回跳。 */
const RETRY_AFTER = 60_000;
const LAST_ATTEMPT = "ledger:login-attempt";

type Deps = {
  fetch: typeof fetch;
  here: () => Here;
  assign: (url: string) => void;
  storage: Pick<Storage, "getItem" | "setItem">;
  now: () => number;
};

/** 包一層 fetch：不跟著 Access 的轉址走，被轉去登入時導到重新登入的網址，並丟出 LoginRequired。 */
export function accessFetch({ fetch, here, assign, storage, now }: Deps): typeof fetch {
  return async (input, init) => {
    const res = await fetch(input, { ...init, redirect: "manual" });
    if (res.type !== "opaqueredirect") return res;
    const last = Number(storage.getItem(LAST_ATTEMPT) ?? 0);
    if (now() - last >= RETRY_AFTER) {
      storage.setItem(LAST_ATTEMPT, String(now()));
      assign(loginUrl(here()));
    }
    throw new LoginRequired();
  };
}
