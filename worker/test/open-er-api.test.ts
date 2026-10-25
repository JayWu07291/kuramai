import { afterEach, describe, expect, it, vi } from "vitest";
import { openErApi } from "../src/fx";

afterEach(() => vi.restoreAllMocks());

const respond = (body: unknown, status = 200) =>
  vi.spyOn(globalThis, "fetch").mockResolvedValue(Response.json(body, { status }));

describe("openErApi", () => {
  it("用這個幣別當基準抓最新匯率，回傳 1 單位外幣等於多少台幣", async () => {
    const fetch = respond({ result: "success", base_code: "JPY", rates: { TWD: 0.2134, USD: 0.0066 } });

    expect(await openErApi("JPY", "2026-10-25")).toBe(0.2134);
    expect(fetch).toHaveBeenCalledWith("https://open.er-api.com/v6/latest/JPY");
  });

  it.each([
    ["服務回報錯誤", { result: "error", "error-type": "unsupported-code" }, 200],
    ["沒有 TWD", { result: "success", rates: { USD: 1 } }, 200],
    ["HTTP 錯誤", {}, 503],
  ])("%s時丟出錯誤", async (_label, body, status) => {
    respond(body, status);

    await expect(openErApi("JPY", "2026-10-25")).rejects.toThrow();
  });
});
