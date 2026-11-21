export type Operator = "+" | "−" | "×" | "÷";
export type CalcKey = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9" | "00" | "." | Operator | "AC" | "back";

export const OPERATORS: readonly Operator[] = ["+", "−", "×", "÷"];
const MAX_DIGITS = 9;

const isOperator = (s: string): s is Operator => (OPERATORS as readonly string[]).includes(s);

export const hasOperator = (expr: string) => /[+−×÷]/.test(expr);

export const dropTrailingOperator = (expr: string) => (isOperator(expr.slice(-1)) ? expr.slice(0, -1) : expr);

const lastNumber = (expr: string) => expr.split(/[+−×÷]/).pop() ?? "";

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
  const head = expr.slice(0, expr.length - current.length);
  const number = (current + key).replace(/^0+(?=\d)/, "");
  if (number.replace(".", "").length > MAX_DIGITS) return expr;
  return head + number;
}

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
  amount: number | null;
  problem: string | null;
};

export function settle(expr: string, decimals = 0): Settled {
  const tokens = expr.match(/\d+(?:\.\d*)?|[+−×÷]/g);
  if (!tokens || isOperator(tokens[tokens.length - 1])) return { amount: null, problem: null };
  const value = evaluate(tokens);
  if (value === null) return { amount: null, problem: "不能除以 0" };
  const scale = 10 ** decimals;
  const amount = Math.round(Number((value * scale).toFixed(6))) / scale;
  return { amount, problem: amount > 0 ? null : "金額要大於 0" };
}

export type Entry = { expr: string; last: number | null };

export function pressEntry({ expr, last }: Entry, key: CalcKey): Entry {
  if (last !== null && expr === "") {
    if (key === "AC" || key === "back") return { expr: "", last: null };
    if (isOperator(key)) return { expr: press(String(last), key), last: null };
  }
  return { expr: press(expr, key), last: null };
}

export const entryAmount = ({ expr, last }: Entry, decimals = 0): Settled =>
  settle(expr === "" && last !== null ? String(last) : expr, decimals);
