import { describe, expect, it } from "vitest";
import { formatBalance, parseOpeningAmount } from "./accounts";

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
    [12345, "TWD", "12,345"],
    [-500, "TWD", "−500"],
    [0, "TWD", "0"],
    [50000, "JPY", "JPY 50,000"],
  ])("%d %s 寫成「%s」", (n, currency, expected) => {
    expect(formatBalance(n, currency)).toBe(expected);
  });
});
