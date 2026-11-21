import { execFileSync } from "node:child_process";
import { readFileSync, writeFileSync } from "node:fs";
import { parse } from "@babel/parser";

export type Comment = { start: number; end: number; line: number; endLine: number; text: string };

export const BASELINE = "scripts/comment-baseline.json";

const DIRECTIVES = [/^\/\/go:/, /^\/\/nolint\b/, /^\/\/ ?@ts-expect-error\b/, /^\/\/\/ <reference /, /^\/\/ Code generated .* DO NOT EDIT\.$/];

export const isDirective = (text: string) => DIRECTIVES.some((pattern) => pattern.test(text.trim()));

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

function babelRanges(source: string, jsx: boolean): [number, number][] {
  const ast = parse(source, { sourceType: "module", plugins: jsx ? ["typescript", "jsx"] : ["typescript"] });
  return (ast.comments ?? []).map((c) => [c.start!, c.end!]);
}

function lexRanges(source: string, line: boolean, rawQuote: boolean): [number, number][] {
  const ranges: [number, number][] = [];
  let i = 0;
  while (i < source.length) {
    if (line && source.startsWith("//", i)) {
      const end = source.indexOf("\n", i);
      const stop = end === -1 ? source.length : end;
      ranges.push([i, stop]);
      i = stop;
    } else if (source.startsWith("/*", i)) {
      const end = source.indexOf("*/", i + 2);
      const stop = end === -1 ? source.length : end + 2;
      ranges.push([i, stop]);
      i = stop;
    } else if (source[i] === '"' || source[i] === "'" || (rawQuote && source[i] === "`")) {
      const quote = source[i++];
      while (i < source.length && source[i] !== quote && !(quote !== "`" && source[i] === "\n")) {
        if (quote !== "`" && source[i] === "\\") i++;
        i++;
      }
      i++;
    } else {
      i++;
    }
  }
  return ranges;
}

export const LINTED = /\.(ts|tsx|go|css)$/;

export function commentsIn(path: string, source: string): Comment[] {
  let ranges: [number, number][];
  if (path.endsWith(".tsx")) ranges = babelRanges(source, true);
  else if (path.endsWith(".ts")) ranges = babelRanges(source, false);
  else if (path.endsWith(".go")) ranges = lexRanges(source, true, true);
  else if (path.endsWith(".css")) ranges = lexRanges(source, false, false);
  else return [];
  const starts = lineStarts(source);
  return ranges
    .map(([start, end]) => ({ start, end, line: lineOf(starts, start), endLine: lineOf(starts, end - 1), text: source.slice(start, end) }))
    .filter((c) => !isDirective(c.text));
}

export const countLines = (comments: Comment[]) => comments.reduce((n, c) => n + c.endLine - c.line + 1, 0);

const isBlank = (s: string) => s.trim() === "";

export function deleteComments(source: string, comments: Comment[]): string {
  let s = source;
  for (const c of [...comments].sort((a, b) => b.start - a.start)) {
    let { start, end } = c;
    const lineStart = s.lastIndexOf("\n", start - 1) + 1;
    let lineEnd = s.indexOf("\n", end);
    if (lineEnd === -1) lineEnd = s.length;
    const braceBefore = /\{\s*$/.exec(s.slice(lineStart, start));
    const braceAfter = /^\s*\}/.exec(s.slice(end, lineEnd));
    if (braceBefore && braceAfter) {
      start = lineStart + braceBefore.index;
      end += braceAfter[0].length;
    }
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
      s = s.slice(0, start) + s.slice(end + (suffix.length - suffix.trimStart().length));
    }
  }
  return s;
}

export function trackedFiles(): string[] {
  return execFileSync("git", ["ls-files", "--cached", "--others", "--exclude-standard"], { encoding: "utf8" })
    .split(/\r?\n/)
    .filter((f) => LINTED.test(f) && !f.startsWith(".claude/worktrees/"));
}

export function countFiles(files: string[], read: (f: string) => string): Record<string, number> {
  const counts: Record<string, number> = {};
  for (const file of files) {
    let source: string;
    try {
      source = read(file);
    } catch (err) {
      if ((err as NodeJS.ErrnoException).code === "ENOENT") continue;
      throw err;
    }
    const lines = countLines(commentsIn(file, source));
    if (lines > 0) counts[file] = lines;
  }
  return counts;
}

export function compare(baseline: Record<string, number>, current: Record<string, number>) {
  const grew: string[] = [];
  const shrank: string[] = [];
  for (const file of new Set([...Object.keys(baseline), ...Object.keys(current)])) {
    const before = baseline[file] ?? 0;
    const now = current[file] ?? 0;
    if (now > before) grew.push(`${file}: ${before} → ${now}`);
    else if (now < before) shrank.push(`${file}: ${before} → ${now}`);
  }
  return { grew, shrank };
}

export function lowered(baseline: Record<string, number>, current: Record<string, number>): Record<string, number> {
  const entries = Object.entries(baseline)
    .map(([file, before]): [string, number] => [file, Math.min(before, current[file] ?? 0)])
    .filter(([, n]) => n > 0)
    .sort(([a], [b]) => (a < b ? -1 : a > b ? 1 : 0));
  return Object.fromEntries(entries);
}

const sum = (counts: Record<string, number>) => Object.values(counts).reduce((a, b) => a + b, 0);

function main([mode, ...paths]: string[]) {
  const read = (f: string) => readFileSync(f, "utf8");
  if (mode === "--list") {
    const files = trackedFiles().filter((f) => paths.length === 0 || paths.some((p) => f === p || f.startsWith(p.replace(/\/?$/, "/"))));
    for (const file of files) {
      for (const c of commentsIn(file, read(file))) console.log(`${file}:${c.line}\t${c.text.replace(/\s*\n\s*/g, " ⏎ ")}`);
    }
    return;
  }
  if (mode === "--delete") {
    const files = trackedFiles().filter((f) => paths.some((p) => f === p || f.startsWith(p.replace(/\/?$/, "/"))));
    for (const file of files) {
      const source = read(file);
      const comments = commentsIn(file, source);
      if (comments.length) writeFileSync(file, deleteComments(source, comments));
    }
    return;
  }
  const current = countFiles(trackedFiles(), read);
  const baseline: Record<string, number> = JSON.parse(read(BASELINE));
  if (mode === "--update") {
    writeFileSync(BASELINE, `${JSON.stringify(lowered(baseline, current), null, 2)}\n`);
    console.log(`baseline：${sum(baseline)} → ${sum(lowered(baseline, current))} 行`);
    return;
  }
  const { grew, shrank } = compare(baseline, current);
  if (grew.length) {
    console.error(`這些檔案的註解行數超過 ${BASELINE}。程式碼不寫註解：原因寫進 ADR、測試名稱或識別字（CODING_STANDARDS.md）。\n${grew.join("\n")}`);
    process.exit(1);
  }
  if (shrank.length) {
    console.error(`這些檔案的註解變少了。執行 \`node scripts/comments.ts --update\`，降低 ${BASELINE}：\n${shrank.join("\n")}`);
    process.exit(1);
  }
  console.log(`註解 ${sum(current)} 行，沒有超過 baseline。`);
}

if (import.meta.main) main(process.argv.slice(2));
