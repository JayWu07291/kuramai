import { describe, expect, it } from "vitest";
import { loginUrl } from "./access-login";
import { monthFromUrl, urlWithMonth } from "./home-month";

const at = (url: string) => new URL(url, "https://ledger.test");

describe("首頁的月份放在網址", () => {
  it("切到 2026-09 之後網址帶著 month，重新掛載時仍是 2026-09", () => {
    const url = urlWithMonth(at("/"), "2026-09");
    expect(url).toBe("/?month=2026-09");
    // 從其他頁面返回或登入回來，首頁重新掛載時只看得到網址。
    expect(monthFromUrl(at(url), "2026-10")).toBe("2026-09");
  });

  it("網址沒帶月份或格式不對時用當月", () => {
    expect(monthFromUrl(at("/"), "2026-10")).toBe("2026-10");
    expect(monthFromUrl(at("/?month=2026-13"), "2026-10")).toBe("2026-10");
    expect(monthFromUrl(at("/?month=abc"), "2026-10")).toBe("2026-10");
  });

  it("保留網址上其他的查詢參數和 hash", () => {
    expect(urlWithMonth(at("/?x=1&month=2026-08#top"), "2026-09")).toBe("/?x=1&month=2026-09#top");
  });

  it("重新登入的網址帶著首頁的月份", () => {
    const here = at(urlWithMonth(at("/"), "2026-09"));
    expect(loginUrl(here)).toBe("/api/auth/login?next=%2F%3Fmonth%3D2026-09");
  });
});
