import { describe, expect, it } from "vitest";
import { formatDay, shiftDay, shiftMonth } from "./dates";

describe("shiftMonth", () => {
  it.each([
    ["2026-10", -1, "2026-09"],
    ["2026-10", 1, "2026-11"],
    ["2026-01", -1, "2025-12"],
    ["2026-12", 1, "2027-01"],
  ])("%s 移動 %d 個月是 %s", (month, delta, expected) => {
    expect(shiftMonth(month, delta)).toBe(expected);
  });
});

describe("shiftDay", () => {
  it.each([
    ["2026-10-22", -1, "2026-10-21"],
    ["2026-10-22", 1, "2026-10-23"],
    ["2026-03-01", -1, "2026-02-28"],
    ["2024-02-28", 1, "2024-02-29"],
    ["2026-12-31", 1, "2027-01-01"],
  ])("%s 移動 %d 天是 %s", (date, delta, expected) => {
    expect(shiftDay(date, delta)).toBe(expected);
  });
});

describe("formatDay", () => {
  it("今天的日期前面加上「今天」", () => {
    expect(formatDay("2026-10-22", "2026-10-22")).toBe("今天 10/22 星期四");
  });

  it("其他日期只寫月日和星期", () => {
    expect(formatDay("2026-10-21", "2026-10-22")).toBe("10/21 星期三");
  });
});
