import { createHash } from "node:crypto";
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { parse } from "@babel/parser";
import { type Baseline, formatBaseline, ratchet, scanFiles as scanWith, total } from "./ratchet.ts";
import { repoFiles } from "./run.ts";

export type Hit = { word: string; line: number; text: string };
export { formatBaseline };

export const GLOSSARY = "GLOSSARY.md";
export const WORDS_LIST = "scripts/avoid-words-list.json";
export const BASELINE = "scripts/avoid-word-baseline.json";
const EXAMPLES = new Set([GLOSSARY, "test/avoid-words.test.ts"]);

export function loadAvoidWords(read: (f: string) => string): string[] {
  if (existsSync(GLOSSARY)) return avoidWords(read(GLOSSARY));
  return JSON.parse(read(WORDS_LIST)) as string[];
}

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

export const scanFiles = (files: string[], read: (f: string) => string, words: string[]) => scanWith(files, read, (file, source) => hitsIn(file, source, words));

export const { compare, lowered, baselineFrom } = ratchet(fingerprint);

const show = (found: Record<string, Hit[]>) => Object.entries(found).flatMap(([file, hits]) => hits.map((h) => `${file}:${h.line}\t${h.word}\t${h.text}`));

function main([mode]: string[]) {
  const read = (f: string) => readFileSync(f, "utf8");
  const current = scanFiles(scannedFiles(), read, loadAvoidWords(read));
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
