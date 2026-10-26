import { describe, expect, it } from "vitest";
import { estimateCaption, exchangeRateCaption, formatAmount, fxCostCaption, fxGainLossCaption } from "./fx";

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

describe("fxCostCaption", () => {
  it("依換匯成本寫成「≈ NT$2,504・換匯成本」", () => {
    expect(fxCostCaption(8634, { rate: 0.29, isEstimate: false, homeAmount: 2504 })).toBe("≈ NT$2,504・換匯成本");
  });

  it("改用市場匯率時和刷卡一樣寫估算", () => {
    expect(fxCostCaption(1000, { rate: 0.2134, isEstimate: true, homeAmount: 213 })).toBe("≈ NT$213・估算");
  });

  it("換匯成本還在讀、讀不到，或還沒有金額", () => {
    expect(fxCostCaption(1000, { rate: undefined, isEstimate: false, homeAmount: undefined })).toBe("≈ NT$…・換匯成本");
    expect(fxCostCaption(1000, { rate: null, isEstimate: false, homeAmount: null })).toBe("台幣金額存檔後算出");
    expect(fxCostCaption(null, { rate: 0.29, isEstimate: false, homeAmount: 290 })).toBe("");
  });
});

describe("exchangeRateCaption", () => {
  it("寫成 1 單位外幣換多少台幣，台幣在哪一邊都一樣", () => {
    expect(exchangeRateCaption("TWD", "JPY", 14500, 50000)).toBe("1 JPY = 0.29 TWD");
    expect(exchangeRateCaption("JPY", "TWD", 10000, 2700)).toBe("1 JPY = 0.27 TWD");
  });

  it("匯率最多四位小數", () => {
    expect(exchangeRateCaption("TWD", "JPY", 1000, 3333)).toBe("1 JPY = 0.3 TWD");
    expect(exchangeRateCaption("TWD", "USD", 3249, 100)).toBe("1 USD = 32.49 TWD");
    expect(exchangeRateCaption("TWD", "KRW", 2390, 100000)).toBe("1 KRW = 0.0239 TWD");
  });

  it("兩邊的金額還沒都輸入時說明要輸入什麼", () => {
    expect(exchangeRateCaption("TWD", "JPY", 14500, null)).toBe("輸入付出和換到的金額，算出匯率");
  });
});

describe("fxGainLossCaption（#77）", () => {
  it("換少了照支出寫「−」，換多了寫「+」", () => {
    expect(fxGainLossCaption(100)).toBe("匯兌損益 −100");
    expect(fxGainLossCaption(-1250)).toBe("匯兌損益 +1,250");
  });
});
