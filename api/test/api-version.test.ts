import { describe, expect, it } from "vitest";
import updateRequired426 from "../../api-examples/update-required-426.json";
import { API_VERSION_HEADER, MIN_API_VERSION } from "../src/api-version";
import { api, errorCode } from "./helpers";

const withVersion = (version: string) => api("/payment-accounts", { headers: { [API_VERSION_HEADER]: version } });

describe("API 版本", () => {
  it("低於最低版本的請求回 UPDATE_REQUIRED", async () => {
    const res = await withVersion(String(MIN_API_VERSION - 1));
    expect(res.status).toBe(426);
    expect(await res.json()).toEqual(updateRequired426);
  });

  it("等於或高於最低版本的請求照常處理", async () => {
    for (const version of [MIN_API_VERSION, MIN_API_VERSION + 1]) {
      expect((await withVersion(String(version))).status).toBe(200);
    }
  });

  it("沒有 API 版本的請求照常處理", async () => {
    expect((await api("/payment-accounts")).status).toBe(200);
  });

  it("不是整數的 API 版本回 VALIDATION_ERROR", async () => {
    const res = await withVersion("1.5");
    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });
});
