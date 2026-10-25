import { describe, expect, it } from "vitest";
import { cashCountHint, formatBalance, parseCashAmount, parseOpeningAmount } from "./accounts";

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
});
