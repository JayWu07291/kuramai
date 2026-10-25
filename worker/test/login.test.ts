import { describe, expect, it } from "vitest";
import { api } from "./helpers";

const login = (next?: string) =>
  api(`/auth/login${next === undefined ? "" : `?next=${encodeURIComponent(next)}`}`, { redirect: "manual" });

describe("重新登入後轉回原本的畫面", () => {
  it("通過 Access 後轉回 next 的路徑，查詢參數也保留", async () => {
    const res = await login("/categories?kind=income");
    expect(res.status).toBe(302);
    expect(res.headers.get("Location")).toBe("/categories?kind=income");
  });

  it("沒有 next 時轉回首頁", async () => {
    expect((await login()).headers.get("Location")).toBe("/");
  });

  it.each(["//evil.com", "/\\evil.com", "https://evil.com", "evil.com", ""])(
    "next 不是同網站的路徑（%s）時轉回首頁",
    async (next) => {
      expect((await login(next)).headers.get("Location")).toBe("/");
    },
  );
});
