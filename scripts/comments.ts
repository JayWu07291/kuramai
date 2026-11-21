import { execFileSync } from "node:child_process";
import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { parse } from "@babel/parser";

export type Comment = { start: number; end: number; line: number; endLine: number; text: string; cut: Range };
export type Baseline = Record<string, string[]>;

export const BASELINE = "scripts/comment-baseline.json";

export const DIRECTIVES = [
  /^\/\/go:/,
  /^\/\/nolint\b/,
  /^\/\/ ?@ts-expect-error\b/,
  /^\/\/\/ <reference /,
  /^\/\/ Code generated .* DO NOT EDIT\.$/,
  /^#!/,
  /^# shellcheck /,
  /^# yaml-language-server:/,
];

const isDirective = (text: string) => DIRECTIVES.some((pattern) => pattern.test(text.trim()));

type Range = [number, number];
type Found = { range: Range; cut?: Range };

const COMMENT_KEYS = new Set(["comments", "leadingComments", "trailingComments", "innerComments"]);

function emptyJsxContainers(node: unknown, found: Range[] = []): Range[] {
  if (Array.isArray(node)) {
    for (const child of node) emptyJsxContainers(child, found);
  } else if (node && typeof node === "object") {
    const n = node as { type?: string; start?: number; end?: number; expression?: { type?: string } };
    if (n.type === "JSXExpressionContainer" && n.expression?.type === "JSXEmptyExpression") found.push([n.start!, n.end!]);
    for (const [key, child] of Object.entries(node)) if (!COMMENT_KEYS.has(key)) emptyJsxContainers(child, found);
  }
  return found;
}

function babelRanges(source: string, plugins: ("typescript" | "jsx")[]): Found[] {
  const ast = parse(source, { sourceType: "module", plugins });
  const containers = plugins.includes("jsx") ? emptyJsxContainers(ast.program) : [];
  return (ast.comments ?? []).map((c) => {
    const range: Range = [c.start!, c.end!];
    const cut = containers.find(([start, end]) => start <= range[0] && range[1] <= end);
    return { range, cut };
  });
}

type Syntax = {
  lineMarker?: "//" | "#" | "--";
  lineMarkerAt?: "anywhere" | "after-space" | "line-start";
  blocks?: [string, string][];
  quotes?: string;
  rawQuotes?: string;
  escapes?: boolean;
};

function startsLineComment(source: string, i: number, { lineMarker, lineMarkerAt = "anywhere" }: Syntax): boolean {
  if (!lineMarker || !source.startsWith(lineMarker, i)) return false;
  const before = source.slice(source.lastIndexOf("\n", i - 1) + 1, i);
  if (lineMarkerAt === "line-start") return before.trim() === "";
  if (lineMarkerAt === "after-space") return i === 0 || /\s/.test(source[i - 1]);
  return true;
}

function lexRanges(source: string, syntax: Syntax): Found[] {
  const { blocks = [], quotes = "", rawQuotes = "", escapes = true } = syntax;
  const ranges: Found[] = [];
  let i = 0;
  while (i < source.length) {
    const block = blocks.find(([open]) => source.startsWith(open, i));
    if (startsLineComment(source, i, syntax)) {
      const end = source.indexOf("\n", i);
      const stop = end === -1 ? source.length : end;
      ranges.push({ range: [i, stop] });
      i = stop;
    } else if (block) {
      const end = source.indexOf(block[1], i + block[0].length);
      const stop = end === -1 ? source.length : end + block[1].length;
      ranges.push({ range: [i, stop] });
      i = stop;
    } else if (quotes.includes(source[i]) || rawQuotes.includes(source[i])) {
      const quote = source[i++];
      const raw = rawQuotes.includes(quote);
      while (i < source.length && source[i] !== quote && (raw || source[i] !== "\n")) {
        if (!raw && escapes && source[i] === "\\") i++;
        i++;
      }
      i++;
    } else {
      i++;
    }
  }
  return ranges;
}

const C_BLOCK: [string, string] = ["/*", "*/"];
const HASH: Syntax = { lineMarker: "#", lineMarkerAt: "after-space", quotes: `"'` };
const C_LIKE: Syntax = { lineMarker: "//", blocks: [C_BLOCK], quotes: '"' };

const SCANNERS: Record<string, (source: string) => Found[]> = {
  ts: (s) => babelRanges(s, ["typescript"]),
  tsx: (s) => babelRanges(s, ["typescript", "jsx"]),
  go: (s) => lexRanges(s, { lineMarker: "//", blocks: [C_BLOCK], quotes: `"'`, rawQuotes: "`" }),
  css: (s) => lexRanges(s, { blocks: [C_BLOCK], quotes: `"'` }),
  html: (s) => lexRanges(s, { lineMarker: "//", blocks: [C_BLOCK, ["<!--", "-->"]], quotes: `"'` }),
  json: (s) => lexRanges(s, C_LIKE),
  jsonc: (s) => lexRanges(s, C_LIKE),
  strings: (s) => lexRanges(s, C_LIKE),
  sql: (s) => lexRanges(s, { lineMarker: "--", blocks: [C_BLOCK], quotes: `"'`, escapes: false }),
  yml: (s) => lexRanges(s, HASH),
  yaml: (s) => lexRanges(s, HASH),
  sh: (s) => lexRanges(s, HASH),
  example: (s) => lexRanges(s, HASH),
  gitignore: (s) => lexRanges(s, { lineMarker: "#", lineMarkerAt: "line-start" }),
  gitattributes: (s) => lexRanges(s, { lineMarker: "#", lineMarkerAt: "line-start" }),
};

const GENERATED = new Set(["pnpm-lock.yaml"]);

const scannerFor = (path: string) => SCANNERS[path.slice(path.lastIndexOf(".") + 1)];

function lineStarts(source: string): number[] {
  const starts = [0];
  for (let i = 0; i < source.length; i++) if (source[i] === "\n") starts.push(i + 1);
  return starts;
}

function lineOf(starts: number[], offset: number): number {
  let low = 0;
  let high = starts.length - 1;
  while (low < high) {
    const mid = (low + high + 1) >> 1;
    if (starts[mid] <= offset) low = mid;
    else high = mid - 1;
  }
  return low + 1;
}

export function commentsIn(path: string, source: string): Comment[] {
  const scan = scannerFor(path);
  if (!scan) return [];
  const starts = lineStarts(source);
  return scan(source)
    .map(({ range: [start, end], cut }) => ({
      start,
      end,
      line: lineOf(starts, start),
      endLine: lineOf(starts, end - 1),
      text: source.slice(start, end),
      cut: cut ?? [start, end],
    }))
    .filter((c) => !isDirective(c.text));
}

export const fingerprint = (c: Comment) => createHash("sha256").update(c.text.replace(/\s+/g, " ").trim()).digest("hex").slice(0, 12);

const isBlank = (s: string) => s.trim() === "";
const isWord = (ch: string | undefined) => ch !== undefined && /[\w$]/.test(ch);

export function deleteComments(source: string, comments: Comment[]): string {
  let s = source;
  const cuts = [...new Map(comments.map((c) => [c.cut.join(), c.cut])).values()].sort((a, b) => b[0] - a[0]);
  for (const [start, end] of cuts) {
    const lineStart = s.lastIndexOf("\n", start - 1) + 1;
    let lineEnd = s.indexOf("\n", end);
    if (lineEnd === -1) lineEnd = s.length;
    const prefix = s.slice(lineStart, start);
    const suffix = s.slice(end, lineEnd);
    if (isBlank(prefix) && isBlank(suffix)) {
      s = s.slice(0, lineStart) + s.slice(Math.min(lineEnd + 1, s.length));
      const nextEnd = s.indexOf("\n", lineStart);
      const nextLine = s.slice(lineStart, nextEnd === -1 ? s.length : nextEnd);
      const previousLine = s.slice(s.lastIndexOf("\n", lineStart - 2) + 1, Math.max(lineStart - 1, 0));
      if (nextEnd !== -1 && isBlank(nextLine) && (lineStart === 0 || isBlank(previousLine))) {
        s = s.slice(0, lineStart) + s.slice(nextEnd + 1);
      }
    } else if (isBlank(suffix)) {
      s = s.slice(0, lineStart + prefix.trimEnd().length) + s.slice(lineEnd);
    } else {
      const rest = suffix.trimStart();
      const gap = isWord(prefix.at(-1)) && isWord(rest[0]) ? " " : "";
      s = s.slice(0, start) + gap + s.slice(end + (suffix.length - rest.length));
    }
  }
  return s;
}

export function lintedFiles(paths: string[] = []): string[] {
  const under = (f: string) => paths.length === 0 || paths.some((p) => f === p || f.startsWith(p.replace(/\/?$/, "/")));
  return execFileSync("git", ["ls-files", "--cached", "--others", "--exclude-standard"], { encoding: "utf8" })
    .split(/\r?\n/)
    .filter((f) => scannerFor(f) && !GENERATED.has(f) && !f.startsWith(".claude/worktrees/") && under(f));
}

export function scanFiles(files: string[], read: (f: string) => string): Record<string, Comment[]> {
  const found: Record<string, Comment[]> = {};
  for (const file of files) {
    let source: string;
    try {
      source = read(file);
    } catch (err) {
      if ((err as NodeJS.ErrnoException).code === "ENOENT") continue;
      throw err;
    }
    const comments = commentsIn(file, source);
    if (comments.length > 0) found[file] = comments;
  }
  return found;
}

function without(from: string[], remove: string[]): string[] {
  const left = [...from];
  for (const hash of remove) {
    const at = left.indexOf(hash);
    if (at >= 0) left.splice(at, 1);
  }
  return left;
}

export function compare(baseline: Baseline, current: Record<string, Comment[]>) {
  const added: Record<string, Comment[]> = {};
  const removed: Record<string, number> = {};
  for (const file of new Set([...Object.keys(baseline), ...Object.keys(current)])) {
    const allowed = baseline[file] ?? [];
    const comments = current[file] ?? [];
    let budget = [...allowed];
    const extra = comments.filter((c) => {
      const hash = fingerprint(c);
      if (!budget.includes(hash)) return true;
      budget = without(budget, [hash]);
      return false;
    });
    if (extra.length > 0) added[file] = extra;
    if (budget.length > 0) removed[file] = budget.length;
  }
  return { added, removed };
}

export function lowered(baseline: Baseline, current: Record<string, Comment[]>): Baseline {
  const next: Baseline = {};
  for (const file of Object.keys(baseline).sort()) {
    const hashes = (current[file] ?? []).map(fingerprint);
    const kept = without(baseline[file], without(baseline[file], hashes)).sort();
    if (kept.length > 0) next[file] = kept;
  }
  return next;
}

export function baselineFrom(current: Record<string, Comment[]>): Baseline {
  return Object.fromEntries(
    Object.keys(current)
      .sort()
      .map((file) => [file, current[file].map(fingerprint).sort()]),
  );
}

export const formatBaseline = (baseline: Baseline) =>
  Object.keys(baseline).length === 0
    ? "{}\n"
    : `{\n${Object.entries(baseline)
        .map(([file, hashes]) => `  ${JSON.stringify(file)}: ${JSON.stringify(hashes)}`)
        .join(",\n")}\n}\n`;

const total = (baseline: Baseline) => Object.values(baseline).reduce((n, hashes) => n + hashes.length, 0);

function main([mode, ...paths]: string[]) {
  const read = (f: string) => readFileSync(f, "utf8");
  if (mode === "--list") {
    for (const [file, comments] of Object.entries(scanFiles(lintedFiles(paths), read))) {
      for (const c of comments) console.log(`${file}:${c.line}\t${c.text.replace(/\s*\n\s*/g, " ⏎ ")}`);
    }
    return;
  }
  if (mode === "--delete") {
    if (paths.length === 0) throw new Error("--delete 要指定路徑");
    for (const [file, comments] of Object.entries(scanFiles(lintedFiles(paths), read))) {
      writeFileSync(file, deleteComments(read(file), comments));
    }
    return;
  }
  const current = scanFiles(lintedFiles(), read);
  const baseline: Baseline = JSON.parse(read(BASELINE));
  if (mode === "--update") {
    const next = lowered(baseline, current);
    writeFileSync(BASELINE, formatBaseline(next));
    console.log(`baseline：${total(baseline)} → ${total(next)} 則註解`);
    return;
  }
  const { added, removed } = compare(baseline, current);
  if (Object.keys(added).length > 0) {
    const lines = Object.entries(added).flatMap(([file, comments]) => comments.map((c) => `${file}:${c.line}\t${c.text.split("\n")[0]}`));
    console.error(`這些註解不在 ${BASELINE} 裡。程式碼不寫註解：原因寫進 ADR、測試名稱或識別字（CODING_STANDARDS.md）。\n${lines.join("\n")}`);
    process.exit(1);
  }
  if (Object.keys(removed).length > 0) {
    const lines = Object.entries(removed).map(([file, n]) => `${file}：少了 ${n} 則`);
    console.error(`這些檔案的註解變少了。執行 \`node scripts/comments.ts --update\`，從 ${BASELINE} 移除：\n${lines.join("\n")}`);
    process.exit(1);
  }
  console.log(`註解 ${total(baseline)} 則，都在 baseline 裡。`);
}

if (import.meta.main) main(process.argv.slice(2));
