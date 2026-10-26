import { describe, expect, it } from "vitest";
import { cashCountHint, foreignDetail, formatBalance, formatForeign, parseCashAmount, parseOpeningAmount } from "./accounts";

describe("parseOpeningAmount", () => {
  it.each([
    ["10000", 10000],
    ["10,000", 10000],
    [" 1,234 ", 1234],
    ["0", 0],
    ["-500", -500],
    ["−500", -500],
  ])("「%s」是 %d", (text, expected) => {
    expect(parseOpeningAmount(text)).toBe(expected);
  });

  it.each(["", "  ", "1.5", "abc", "1,2,3a", "--5", "9007199254740993"])("「%s」不是期初餘額", (text) => {
    expect(parseOpeningAmount(text)).toBeNull();
  });
});

describe("formatBalance", () => {
  it.each([
    [12345, "12,345"],
    [-500, "−500"],
    [0, "0"],
  ])("%d 寫成「%s」", (n, expected) => {
    expect(formatBalance(n)).toBe(expected);
  });
});

describe("parseCashAmount", () => {
  it.each([
    ["900", 900],
    ["1,050", 1050],
    ["0", 0],
  ])("「%s」是 %d", (text, expected) => {
    expect(parseCashAmount(text)).toBe(expected);
  });

  it.each(["", "-100", "−100", "1.5", "abc"])("「%s」不是錢包裡的金額", (text) => {
    expect(parseCashAmount(text)).toBeNull();
  });

  it("外幣可以有兩位小數", () => {
    expect(parseCashAmount("1,234.5", 2)).toBe(1234.5);
    expect(parseCashAmount("9.99", 2)).toBe(9.99);
    expect(parseCashAmount("9.999", 2)).toBeNull();
  });
});

describe("外幣帳戶", () => {
  it("原幣餘額寫幣別代碼", () => {
    expect(formatForeign("JPY", 49000)).toBe("JPY 49,000");
    expect(formatForeign("USD", -12.5)).toBe("USD −12.5");
  });

  it("帳戶列的第二行是換匯成本", () => {
    expect(foreignDetail({ amount: 49000, rate: 0.29 }, 14210)).toBe("換匯成本 0.29");
    expect(foreignDetail({ amount: 0, rate: null }, 0)).toBe("還沒換匯");
    // 換回台幣時用市場匯率估算過，原幣歸零後還剩一點台幣成本。
    expect(foreignDetail({ amount: 0, rate: null }, 12)).toBe("沒有換匯成本");
  });
});

describe("cashCountHint", () => {
  it.each([
    [null, "輸入錢包裡的現金，先看差額再記入"],
    [100, "錢包比帳上少 100，記成 100 元的未記錄的現金支出"],
    [-50, "錢包比帳上多 50，記成 −50 元的未記錄的現金支出"],
    [0, "錢包和帳上一樣，不用記入"],
  ])("差額 %s：「%s」", (difference, expected) => {
    expect(cashCountHint(difference)).toBe(expected);
  });

  it("外幣現金的差額寫幣別，記入的是換算後的台幣", () => {
    expect(cashCountHint(1000, { currency: "JPY", homeDifference: 290 })).toBe("錢包比帳上少 1,000 JPY，記成 290 元的未記錄的現金支出");
    expect(cashCountHint(-500, { currency: "JPY", homeDifference: -145 })).toBe("錢包比帳上多 500 JPY，記成 −145 元的未記錄的現金支出");
    expect(cashCountHint(1000, { currency: "JPY", homeDifference: null })).toBe("錢包比帳上少 1,000 JPY，台幣金額之後補上");
  });

  it("修改盤點時差額重算成 0：先說明記入後會刪除這筆盤點", () => {
    expect(cashCountHint(0, undefined, true)).toBe("錢包和帳上一樣，記入後刪除這筆盤點");
    expect(cashCountHint(100, undefined, true)).toBe("錢包比帳上少 100，記成 100 元的未記錄的現金支出");
  });
});
