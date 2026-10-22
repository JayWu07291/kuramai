import { describe, expect, it } from "vitest";
import { shiftMonth } from "./dates";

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
