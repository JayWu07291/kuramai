import { describe, expect, it } from "vitest";
import { accessFetch, LoginRequired, loginUrl } from "./access-login";

const memory = () => {
  const data = new Map<string, string>();
  return {
    getItem: (k: string) => data.get(k) ?? null,
    setItem: (k: string, v: string) => void data.set(k, v),
  };
};

/** 回傳固定 type 的假 fetch；同時記下呼叫時帶的 init。 */
function fakeFetch(type: ResponseType) {
  const calls: (RequestInit | undefined)[] = [];
  const fetch = async (_input: RequestInfo | URL, init?: RequestInit) => {
    calls.push(init);
    return { type, ok: type !== "opaqueredirect", status: type === "opaqueredirect" ? 0 : 200 } as Response;
  };
  return { fetch, calls };
}

function setup(type: ResponseType, now = () => 1_000_000) {
  const { fetch, calls } = fakeFetch(type);
  const visits: string[] = [];
  const storage = memory();
  const wrapped = accessFetch({
    fetch,
    here: () => ({ pathname: "/transactions/abc", search: "?x=1", hash: "" }),
    assign: (url) => void visits.push(url),
    storage,
    now,
  });
  return { wrapped, calls, visits };
}

describe("登入過期時重新登入", () => {
  it("不跟著 Access 的轉址走", async () => {
    const { wrapped, calls } = setup("basic");
    await wrapped("/api/bootstrap");
    expect(calls[0]?.redirect).toBe("manual");
  });

  it("正常的回應照原樣交回去", async () => {
    const { wrapped, visits } = setup("basic");
    expect((await wrapped("/api/bootstrap")).ok).toBe(true);
    expect(visits).toEqual([]);
  });

  it("被 Access 轉去登入時，整頁導到重新登入的網址，並丟出 401 讓同步模組稍後重送", async () => {
    const { wrapped, visits } = setup("opaqueredirect");
    const err = await wrapped("/api/bootstrap").catch((e: unknown) => e);
    expect(err).toBeInstanceOf(LoginRequired);
    expect((err as LoginRequired).status).toBe(401);
    expect(visits).toEqual(["/api/auth/login?next=%2Ftransactions%2Fabc%3Fx%3D1"]);
  });

  it("剛導向過一次就不再導向，避免設定有問題時一直轉址", async () => {
    let t = 1_000_000;
    const { wrapped, visits } = setup("opaqueredirect", () => t);
    await wrapped("/api/bootstrap").catch(() => {});
    t += 10_000;
    await wrapped("/api/bootstrap").catch(() => {});
    expect(visits).toHaveLength(1);
    t += 60_000;
    await wrapped("/api/bootstrap").catch(() => {});
    expect(visits).toHaveLength(2);
  });

  it("重新登入的網址帶著目前的路徑", () => {
    expect(loginUrl({ pathname: "/", search: "", hash: "" })).toBe("/api/auth/login?next=%2F");
  });
});
