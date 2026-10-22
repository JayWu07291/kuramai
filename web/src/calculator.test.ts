import { describe, expect, it } from "vitest";
import { type CalcKey, press, settle } from "./calculator";

const type = (...keys: CalcKey[]) => keys.reduce(press, "");

describe("settle", () => {
  it("87+87 的結果是 174", () => {
    expect(settle("87+87")).toEqual({ amount: 174, problem: null });
  });

  it("先乘除後加減", () => {
    expect(settle("2+3×4")).toEqual({ amount: 14, problem: null });
    expect(settle("100−20÷4")).toEqual({ amount: 95, problem: null });
  });

  it("台幣金額四捨五入到元", () => {
    expect(settle("100÷3").amount).toBe(33);
    expect(settle("12.5").amount).toBe(13);
  });

  it("沒有輸入時沒有金額，也不提示", () => {
    expect(settle("")).toEqual({ amount: null, problem: null });
  });

  it("算式還沒打完（結尾是運算符號）時沒有金額，也不提示", () => {
    expect(settle("87+")).toEqual({ amount: null, problem: null });
  });

  it("除以 0 不能送出，並提示原因", () => {
    expect(settle("5÷0")).toEqual({ amount: null, problem: "不能除以 0" });
    expect(settle("5÷0+1")).toEqual({ amount: null, problem: "不能除以 0" });
  });

  it.each(["5−8", "3−3", "0", "0.4"])("結果小於等於 0（%s）不能送出，並提示原因", (expr) => {
    expect(settle(expr).problem).toBe("金額要大於 0");
  });
});

describe("press", () => {
  it("數字接在後面", () => {
    expect(type("8", "7", "+", "8", "7")).toBe("87+87");
  });

  it("連按運算符號時，換成最後按的那一個", () => {
    expect(type("8", "+", "×")).toBe("8×");
  });

  it("還沒輸入數字時，按運算符號沒有作用", () => {
    expect(type("+", "×")).toBe("");
  });

  it("AC 清空，退格刪掉最後一個字", () => {
    expect(type("8", "7", "+", "back")).toBe("87");
    expect(type("8", "7", "+", "5", "AC")).toBe("");
  });

  it("同一個數字只能有一個小數點；開頭按小數點補 0", () => {
    expect(type(".", "5", ".", "5")).toBe("0.55");
    expect(type("1", ".", "5", "+", "2", ".", ".")).toBe("1.5+2.");
  });

  it("數字開頭不會有多餘的 0", () => {
    expect(type("0", "0", "7")).toBe("7");
    expect(type("00", "5")).toBe("5");
    expect(type("5", "+", "0", "3")).toBe("5+3");
  });

  it("一個數字最多 9 位", () => {
    const nine = Array<CalcKey>(9).fill("9");
    expect(type(...nine, "9")).toBe("999999999");
    expect(type(...nine, "+", "1")).toBe("999999999+1");
  });
});
