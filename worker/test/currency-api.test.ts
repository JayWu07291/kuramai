import { afterEach, describe, expect, it, vi } from "vitest";
import { currencyApi } from "../src/fx";

afterEach(() => vi.restoreAllMocks());

const JSDELIVR = "https://cdn.jsdelivr.net/npm/@fawazahmed0/currency-api";
const PAGES = "currency-api.pages.dev";
const signal = new AbortController().signal;

/** 假的 fetch：依網址回應；沒列到的網址回 404。值是 Error 時表示連不上。 */
function respond(routes: Record<string, unknown>) {
  return vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const url = String(input);
    const hit = Object.entries(routes).find(([prefix]) => url.startsWith(prefix));
    if (!hit) return new Response("not found", { status: 404 });
    if (hit[1] instanceof Error) throw hit[1];
    if (typeof hit[1] === "number") return new Response("", { status: hit[1] });
    return Response.json(hit[1]);
  });
}

const jpy = (twd: number) => ({ date: "x", jpy: { twd, usd: 0.0066 } });
const urls = (fetch: ReturnType<typeof respond>) => fetch.mock.calls.map(([u]) => String(u));

describe("currencyApi", () => {
  it("過去的交易日用那一天的匯率", async () => {
    const fetch = respond({ [`${JSDELIVR}@2025-01-03/`]: jpy(0.2091) });

    expect(await currencyApi("JPY", "2025-01-03", signal)).toBe(0.2091);
    expect(urls(fetch)).toEqual([`${JSDELIVR}@2025-01-03/v1/currencies/jpy.min.json`]);
    expect(fetch.mock.calls[0][1]).toMatchObject({ signal });
  });

  it.each([
    ["今天", new Date().toISOString().slice(0, 10)],
    ["未來", "2999-01-01"],
  ])("交易日是%s時用最新匯率", async (_label, date) => {
    const fetch = respond({ [`${JSDELIVR}@latest/`]: jpy(0.2134) });

    expect(await currencyApi("JPY", date, signal)).toBe(0.2134);
    expect(urls(fetch)).toEqual([`${JSDELIVR}@latest/v1/currencies/jpy.min.json`]);
  });

  it("jsDelivr 失敗時改用 pages.dev", async () => {
    const fetch = respond({ [JSDELIVR]: 503, [`https://2025-01-03.${PAGES}/`]: jpy(0.2091) });

    expect(await currencyApi("JPY", "2025-01-03", signal)).toBe(0.2091);
    expect(urls(fetch)).toEqual([
      `${JSDELIVR}@2025-01-03/v1/currencies/jpy.min.json`,
      `https://2025-01-03.${PAGES}/v1/currencies/jpy.min.json`,
    ]);
  });

  it("那一天沒有資料（兩邊都 404）時改用最新匯率", async () => {
    respond({ [`${JSDELIVR}@latest/`]: jpy(0.2134) });

    expect(await currencyApi("JPY", "2023-06-01", signal)).toBe(0.2134);
  });

  it("那一天的資料抓不到但不是 404 時丟出錯誤，不拿今天的匯率頂替", async () => {
    const fetch = respond({ [JSDELIVR]: new Error("連不上"), [`https://2025-01-03.${PAGES}/`]: 503, [`${JSDELIVR}@latest/`]: jpy(1) });

    await expect(currencyApi("JPY", "2025-01-03", signal)).rejects.toThrow();
    expect(urls(fetch).some((u) => u.includes("latest"))).toBe(false);
  });

  it("回應裡沒有 TWD 時丟出錯誤", async () => {
    respond({ [JSDELIVR]: { date: "x", jpy: { usd: 0.0066 } }, [`https://2025-01-03.${PAGES}/`]: { jpy: {} } });

    await expect(currencyApi("JPY", "2025-01-03", signal)).rejects.toThrow();
  });
});
