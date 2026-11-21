export class LoginRequired extends Error {
  readonly status = 401;
  constructor() {
    super("登入已過期，正在重新登入");
  }
}

type Here = Pick<Location, "pathname" | "search" | "hash">;

export const loginUrl = (here: Here) =>
  `/api/auth/login?next=${encodeURIComponent(here.pathname + here.search + here.hash)}`;

const RETRY_AFTER = 60_000;
const LAST_ATTEMPT = "ledger:login-attempt";

type Deps = {
  fetch: typeof fetch;
  here: () => Here;
  assign: (url: string) => void;
  storage: Pick<Storage, "getItem" | "setItem">;
  now: () => number;
};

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
