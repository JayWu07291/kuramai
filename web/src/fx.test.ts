import { describe, expect, it } from "vitest";
import { currencyLock, estimateCaption, formatAmount } from "./fx";

const cash = { id: 1, name: "現金", icon: null, currency: "TWD", isCash: true };
const bank = { id: 2, name: "玉山綜存", icon: null, currency: "TWD", isCash: false };

describe("estimateCaption", () => {
  it("外幣金額乘上匯率四捨五入，寫成「≈ NT$38・估算」", () => {
    expect(estimateCaption(180, 0.2134)).toBe("≈ NT$38・估算");
    expect(estimateCaption(50000, 0.2134)).toBe("≈ NT$10,670・估算");
  });

  it("還沒有金額時不顯示", () => {
    expect(estimateCaption(null, 0.2134)).toBe("");
  });

  it("匯率還在讀時先寫「≈ NT$…・估算」", () => {
    expect(estimateCaption(180, undefined)).toBe("≈ NT$…・估算");
  });

  it("抓不到匯率時說明存檔後會補算", () => {
    expect(estimateCaption(180, null)).toBe("估算金額存檔後補上");
  });
});

describe("formatAmount", () => {
  it("千分位，外幣最多兩位小數，不補 .00", () => {
    expect(formatAmount(1234)).toBe("1,234");
    expect(formatAmount(9.99)).toBe("9.99");
    expect(formatAmount(12.5)).toBe("12.5");
  });
});

describe("currencyLock", () => {
  it("從台幣銀行帳戶付的支出可以選外幣", () => {
    expect(currencyLock("expense", bank)).toBeNull();
  });

  it("現金帳戶只能記台幣（外幣現金沒有估算金額）", () => {
    expect(currencyLock("expense", cash)).toBe("現金帳戶只能記台幣");
  });

  it("收入只能記台幣", () => {
    expect(currencyLock("income", bank)).toBe("收入只能記台幣");
  });

  it("外幣帳戶也不能估算", () => {
    expect(currencyLock("expense", { ...bank, currency: "JPY" })).toBe("外幣帳戶只能記帳戶的幣別");
  });
});
