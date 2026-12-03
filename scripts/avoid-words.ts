import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";
import { parse } from "@babel/parser";
import { repoFiles } from "./run.ts";

export type Hit = { word: string; line: number; text: string };
export type Baseline = Record<string, string[]>;

export const GLOSSARY = "GLOSSARY.md";
export const BASELINE = "scripts/avoid-word-baseline.json";
const EXAMPLES = new Set([GLOSSARY, "test/avoid-words.test.ts"]);

export function avoidWords(glossary: string): string[] {
  const lines = glossary.split(/\r?\n/);
  const isAvoid = (line: string) => line.startsWith("_Avoid_:");
  const usedElsewhere = lines.filter((line) => !isAvoid(line)).join("\n");
  const words = lines
    .filter(isAvoid)
    .flatMap((line) => line.slice("_Avoid_:".length).replace(/（[^）]*）/g, "").split("、"))
    .map((word) => word.trim())
    .filter((word) => word !== "" && !word.includes("「") && !usedElsewhere.includes(word));
  return [...new Set(words)];
}

type Piece = { start: number; text: string };

function tsStrings(source: string): Piece[] {
  const ast = parse(source, { sourceType: "module", plugins: ["typescript"], tokens: true });
  return (ast.tokens ?? [])
    .filter((t) => typeof t.value === "string" && t.start !== undefined && source[t.start] !== "/" && /^["'`}]/.test(source[t.start]))
    .map((t) => ({ start: t.start!, text: source.slice(t.start!, t.end!) }));
}

function goStrings(source: string): Piece[] {
  const pieces: Piece[] = [];
  let i = 0;
  while (i < source.length) {
    if (source.startsWith("//", i)) {
      const end = source.indexOf("\n", i);
      i = end === -1 ? source.length : end;
    } else if (source.startsWith("/*", i)) {
      const end = source.indexOf("*/", i + 2);
      i = end === -1 ? source.length : end + 2;
    } else if (`"'\``.includes(source[i])) {
      const start = i;
      const quote = source[i++];
      while (i < source.length && source[i] !== quote && (quote === "`" || source[i] !== "\n")) {
        if (quote !== "`" && source[i] === "\\") i++;
        i++;
      }
      i++;
      pieces.push({ start, text: source.slice(start, i) });
    } else {
      i++;
    }
  }
  return pieces;
}

const SCANNERS: Record<string, (source: string) => Piece[]> = {
  ts: tsStrings,
  go: goStrings,
  md: (source) => [{ start: 0, text: source }],
};

const scannerFor = (path: string) => (EXAMPLES.has(path) ? undefined : SCANNERS[path.slice(path.lastIndexOf(".") + 1)]);

const isLatin = (word: string) => /^[\x20-\x7e]+$/.test(word);
const escape = (word: string) => word.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
const pattern = (word: string) => new RegExp(isLatin(word) ? `(?<![\\w-])${escape(word)}(?![\\w-])` : escape(word), "g");

export function hitsIn(path: string, source: string, words: string[]): Hit[] {
  const scan = scannerFor(path);
  if (!scan) return [];
  const lines = source.split("\n");
  const lineOf = (offset: number) => source.slice(0, offset).split("\n").length;
  const hits: Hit[] = [];
  for (const piece of scan(source)) {
    for (const word of words) {
      for (const m of piece.text.matchAll(pattern(word))) {
        const line = lineOf(piece.start + m.index);
        const text = lines[line - 1].trim();
        if (isLatin(word) && !/\p{Script=Han}/u.test(text)) continue;
        hits.push({ word, line, text });
      }
    }
  }
  return hits.sort((a, b) => a.line - b.line || a.word.localeCompare(b.word));
}

export const fingerprint = (h: Hit) => createHash("sha256").update(`${h.word}\n${h.text.replace(/\s+/g, " ")}`).digest("hex").slice(0, 12);

export function scannedFiles(): string[] {
  return repoFiles().filter((f) => scannerFor(f) && !f.startsWith(".claude/worktrees/") && !f.startsWith("node_modules/"));
}

export function scanFiles(files: string[], read: (f: string) => string, words: string[]): Record<string, Hit[]> {
  const found: Record<string, Hit[]> = {};
  for (const file of files) {
    let source: string;
    try {
      source = read(file);
    } catch (err) {
      if ((err as NodeJS.ErrnoException).code === "ENOENT") continue;
      throw err;
    }
    const hits = hitsIn(file, source, words);
    if (hits.length > 0) found[file] = hits;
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

export function compare(baseline: Baseline, current: Record<string, Hit[]>) {
  const added: Record<string, Hit[]> = {};
  const removed: Record<string, number> = {};
  for (const file of new Set([...Object.keys(baseline), ...Object.keys(current)])) {
    let budget = [...(baseline[file] ?? [])];
    const extra = (current[file] ?? []).filter((h) => {
      const hash = fingerprint(h);
      if (!budget.includes(hash)) return true;
      budget = without(budget, [hash]);
      return false;
    });
    if (extra.length > 0) added[file] = extra;
    if (budget.length > 0) removed[file] = budget.length;
  }
  return { added, removed };
}

export function lowered(baseline: Baseline, current: Record<string, Hit[]>): Baseline {
  const next: Baseline = {};
  for (const file of Object.keys(baseline).sort()) {
    const hashes = (current[file] ?? []).map(fingerprint);
    const kept = without(baseline[file], without(baseline[file], hashes)).sort();
    if (kept.length > 0) next[file] = kept;
  }
  return next;
}

export function baselineFrom(current: Record<string, Hit[]>): Baseline {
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

const show = (found: Record<string, Hit[]>) => Object.entries(found).flatMap(([file, hits]) => hits.map((h) => `${file}:${h.line}\t${h.word}\t${h.text}`));

function main([mode]: string[]) {
  const read = (f: string) => readFileSync(f, "utf8");
  const current = scanFiles(scannedFiles(), read, avoidWords(read(GLOSSARY)));
  if (mode === "--list") {
    for (const line of show(current)) console.log(line);
    return;
  }
  const baseline: Baseline = JSON.parse(read(BASELINE));
  if (mode === "--update") {
    const next = lowered(baseline, current);
    writeFileSync(BASELINE, formatBaseline(next));
    console.log(`baseline：${total(baseline)} → ${total(next)} 處`);
    return;
  }
  const { added, removed } = compare(baseline, current);
  if (Object.keys(added).length > 0) {
    console.error(`這些地方用了 ${GLOSSARY} 的 _Avoid_ 詞，不在 ${BASELINE} 裡。改用 ${GLOSSARY} 的詞：\n${show(added).join("\n")}`);
    process.exit(1);
  }
  if (Object.keys(removed).length > 0) {
    const lines = Object.entries(removed).map(([file, n]) => `${file}：少了 ${n} 處`);
    console.error(`這些檔案的 _Avoid_ 詞變少了。執行 \`node scripts/avoid-words.ts --update\`，從 ${BASELINE} 移除：\n${lines.join("\n")}`);
    process.exit(1);
  }
  console.log(`_Avoid_ 詞 ${total(baseline)} 處，都在 baseline 裡。`);
}

if (import.meta.main) main(process.argv.slice(2));
