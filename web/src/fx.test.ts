import { describe, expect, it } from "vitest";
import { type FxEntry, revalue } from "../../worker/src/fx-cost";
import { currencyLock, estimateCaption, exchangeRateCaption, formatAmount, fxGainLossCaption, fxCostCaption, fxCostValue } from "./fx";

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

  it("台幣現金帳戶只能記台幣", () => {
    expect(currencyLock("expense", cash)).toEqual({ currency: "TWD", reason: "付款帳戶是現金，只能記台幣", fixed: false });
  });

  it("收入存進台幣銀行帳戶時可以選外幣，存進台幣現金帳戶只能記台幣", () => {
    expect(currencyLock("income", bank)).toBeNull();
    expect(currencyLock("income", cash)).toEqual({ currency: "TWD", reason: "存入帳戶是現金，只能記台幣", fixed: false });
  });

  it("收入存進外幣帳戶時，幣別鎖定成帳戶的幣別", () => {
    const jpy = { ...bank, name: "玉山日圓活存", currency: "JPY" };

    expect(currencyLock("income", jpy)).toEqual({ currency: "JPY", reason: "存入帳戶是玉山日圓活存，幣別固定為 JPY", fixed: true });
  });

  it("付款帳戶是外幣現金時，幣別鎖定成帳戶的幣別", () => {
    const jpy = { ...cash, name: "現金（JPY）", currency: "JPY" };

    expect(currencyLock("expense", jpy)).toEqual({ currency: "JPY", reason: "付款帳戶是現金（JPY），幣別固定為 JPY", fixed: true });
  });
});

describe("fxCostValue", () => {
  const cost = { balance: 50000, rate: 0.29, cost: 14500 };
  const none = { balance: 0, rate: null, cost: 0 };

  it("原幣餘額夠時用換匯成本，不是估算", () => {
    expect(fxCostValue(1000, cost, 0.2134)).toEqual({ rate: 0.29, isEstimate: false, homeAmount: 290 });
  });

  it("原幣餘額剛好用完時，台幣金額是剩下的台幣成本", () => {
    // 50000 × 0.2901 = 14505，剛好用完時不乘匯率，直接扣掉剩下的 14500。
    expect(fxCostValue(50000, { balance: 50000, rate: 0.2901, cost: 14500 }, 0.2134)).toEqual({
      rate: 0.2901, isEstimate: false, homeAmount: 14500,
    });
  });

  it("原幣餘額不夠或還沒換匯時用市場匯率估算", () => {
    expect(fxCostValue(50001, cost, 0.2134)).toEqual({ rate: 0.2134, isEstimate: true, homeAmount: 10670 });
    expect(fxCostValue(1000, none, 0.2134)).toEqual({ rate: 0.2134, isEstimate: true, homeAmount: 213 });
  });

  it("流入外幣帳戶（收入、同幣別外幣帳戶之間的轉帳）不看原幣餘額夠不夠，有換匯成本就用", () => {
    expect(fxCostValue(50001, cost, 0.2134, true)).toEqual({ rate: 0.29, isEstimate: false, homeAmount: 14500 });
    expect(fxCostValue(1000, none, 0.2134, true)).toEqual({ rate: 0.2134, isEstimate: true, homeAmount: 213 });
  });

  it("換匯成本或市場匯率還在讀時是 undefined，讀不到時是 null", () => {
    expect(fxCostValue(1000, undefined, 0.2134)).toEqual({ rate: undefined, isEstimate: false, homeAmount: undefined });
    expect(fxCostValue(1000, null, 0.2134)).toEqual({ rate: null, isEstimate: false, homeAmount: null });
    expect(fxCostValue(1000, none, undefined)).toEqual({ rate: undefined, isEstimate: true, homeAmount: undefined });
    expect(fxCostValue(1000, none, null)).toEqual({ rate: null, isEstimate: true, homeAmount: null });
  });

  it("原幣餘額剛好用完時，記帳頁算出的台幣金額和存檔後重算的一樣", () => {
    // 換 3 次日圓、付 2 次，最後一筆把剩下的日圓剛好用完。
    const entry = (txId: string, date: string, orig: number, fixed: number | null): FxEntry => ({
      txId, date, createdAt: `${date}T00:00:00Z`, opening: false, orig, fixed,
    });
    const entries = [
      entry("a", "2027-10-01", 33333, 10000),
      entry("b", "2027-10-02", -12345.67, null),
      entry("c", "2027-10-03", 777.77, 233),
      entry("d", "2027-10-04", -9999.99, null),
      entry("last", "2027-10-05", -11765.11, null),
    ];
    const { values, before } = revalue(entries, () => 0.2134);
    const state = before.get("last")!;
    expect(state.balance).toBe(11765.11);

    expect(fxCostValue(11765.11, state, 0.2134).homeAmount).toBe(-values.get("last")!.amount);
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
