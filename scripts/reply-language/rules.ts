export type Verdict = { block: false } | { block: true; reason: string };

const MIN_LENGTH = 80;
const LETTERS_PER_HAN = 3;

export const REASON = "上一則回覆主要是英文。請用繁體中文重寫上一則回覆，程式碼、指令和技術名詞保留英文。";

const FENCED_CODE = /^ {0,3}(`{3,}|~{3,})[^\n]*\n[\s\S]*?(?:^ {0,3}\1[\t ]*$|(?![\s\S]))/gm;
const INLINE_CODE = /(`+)[^`]*?\1/g;
const URL = /\b[a-z][a-z0-9+.-]*:\/\/\S+/gi;

const withoutCodeAndUrls = (reply: string) => reply.replace(FENCED_CODE, " ").replace(INLINE_CODE, " ").replace(URL, " ");

const count = (text: string, pattern: RegExp) => text.match(pattern)?.length ?? 0;

function isMostlyEnglish(reply: string): boolean {
  const text = withoutCodeAndUrls(reply).trim();
  if ([...text].length < MIN_LENGTH) return false;
  return count(text, /[A-Za-z]/g) > LETTERS_PER_HAN * count(text, /\p{Script=Han}/gu);
}

export function judge(reply: string, stopHookActive: boolean): Verdict {
  if (stopHookActive || !isMostlyEnglish(reply)) return { block: false };
  return { block: true, reason: REASON };
}
