// 記帳頁的計算機：畫面上暫存算式，按 OK 時算出結果，只存結果（設計系統的 Keypad）。
// 減號用 U+2212「−」，和畫面上顯示的一樣。

export type Operator = "+" | "−" | "×" | "÷";
export type CalcKey = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9" | "00" | "." | Operator | "AC" | "back";

export const OPERATORS: readonly Operator[] = ["+", "−", "×", "÷"];
const MAX_DIGITS = 9;

const isOperator = (s: string): s is Operator => (OPERATORS as readonly string[]).includes(s);

/** 算式裡有沒有運算符號；只有一個數字時金額框不顯示算式。 */
export const hasOperator = (expr: string) => /[+−×÷]/.test(expr);

/** 算式還沒打完（結尾是運算符號）時，去掉結尾那個符號，先算前面那段。 */
export const dropTrailingOperator = (expr: string) => (isOperator(expr.slice(-1)) ? expr.slice(0, -1) : expr);

/** 算式最後一個數字（還沒打數字時是空字串）。 */
const lastNumber = (expr: string) => expr.split(/[+−×÷]/).pop() ?? "";

/** 按一個鍵之後的算式。 */
export function press(expr: string, key: CalcKey): string {
  if (key === "AC") return "";
  if (key === "back") return expr.slice(0, -1);

  if (isOperator(key)) {
    if (expr === "") return expr;
    return isOperator(expr.slice(-1)) ? expr.slice(0, -1) + key : expr + key;
  }

  const current = lastNumber(expr);
  if (key === ".") {
    if (current.includes(".")) return expr;
    return expr + (current === "" ? "0." : ".");
  }
  // 數字開頭不留多餘的 0：只有 0 的數字再按數字時，取代那個 0。
  const head = expr.slice(0, expr.length - current.length);
  const number = (current + key).replace(/^0+(?=\d)/, "");
  if (number.replace(".", "").length > MAX_DIGITS) return expr;
  return head + number;
}

/** 先乘除後加減；除以 0 時回傳 null。 */
function evaluate(tokens: string[]): number | null {
  const terms: number[] = [];
  let sign = 1;
  let current = Number(tokens[0]);
  for (let i = 1; i < tokens.length; i += 2) {
    const op = tokens[i];
    const n = Number(tokens[i + 1]);
    if (op === "×") current *= n;
    else if (op === "÷") {
      if (n === 0) return null;
      current /= n;
    } else {
      terms.push(sign * current);
      sign = op === "+" ? 1 : -1;
      current = n;
    }
  }
  terms.push(sign * current);
  return terms.reduce((a, b) => a + b, 0);
}

export type Settled = {
  /** 算出的金額（台幣四捨五入到元，外幣到兩位小數）；沒輸入、算式沒打完或不合法時是 null。 */
  amount: number | null;
  /** 不能送出的原因，顯示在金額框；沒打完的算式不算問題。 */
  problem: string | null;
};

/** 算出算式的結果，四捨五入到 decimals 位小數（台幣 0、外幣 2），並判斷能不能送出。結果必須大於 0。 */
export function settle(expr: string, decimals = 0): Settled {
  const tokens = expr.match(/\d+(?:\.\d*)?|[+−×÷]/g);
  if (!tokens || isOperator(tokens[tokens.length - 1])) return { amount: null, problem: null };
  const value = evaluate(tokens);
  if (value === null) return { amount: null, problem: "不能除以 0" };
  const scale = 10 ** decimals;
  // 先消掉浮點誤差，0.1+0.2 才會是 0.3、1.005 才會進位。
  const amount = Math.round(Number((value * scale).toFixed(6))) / scale;
  return { amount, problem: amount > 0 ? null : "金額要大於 0" };
}

/**
 * 金額框的內容：輸入的算式，加上點常用品項帶入的上次金額。
 * 上次金額只在還沒輸入時有效，顯示成淡色，直接按 OK 就用它記帳。
 */
export type Entry = { expr: string; last: number | null };

/**
 * 按一個鍵之後的金額框。有上次金額時：按數字從頭輸入、取代上次金額；
 * 先按運算符號會接在上次金額後面算（177 按 + 變成 177+）；按 AC 或退格清掉上次金額。
 */
export function pressEntry({ expr, last }: Entry, key: CalcKey): Entry {
  if (last !== null && expr === "") {
    if (key === "AC" || key === "back") return { expr: "", last: null };
    if (isOperator(key)) return { expr: press(String(last), key), last: null };
  }
  return { expr: press(expr, key), last: null };
}

/** 金額框的金額：還沒輸入時用上次金額，否則算出算式。 */
export const entryAmount = ({ expr, last }: Entry, decimals = 0): Settled =>
  settle(expr === "" && last !== null ? String(last) : expr, decimals);
