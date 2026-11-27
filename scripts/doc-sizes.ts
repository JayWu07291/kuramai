import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";

export type Sizes = Record<string, number>;

export const BASELINE = "scripts/doc-size-baseline.json";
export const RULES = "CODING_STANDARDS.md 的「Comments and docs」";
export const AGENTS_MD = "AGENTS.md";
export const AGENTS_MD_LIMIT = 24000;

const ROOT_GUIDES = new Set([AGENTS_MD, "CLAUDE.md", "CODING_STANDARDS.md", ".github/runner/README.md"]);

export const isGuide = (path: string) => ROOT_GUIDES.has(path) || /^docs\/agents\/[^/]+\.md$/.test(path);

function problemFor(file: string, allowed: number | undefined, size: number | undefined): string | undefined {
  if (size === undefined) return `${file}：基準 ${allowed} bytes，檔案已不存在。在同一個 PR 從 ${BASELINE} 刪除這一筆。`;
  if (allowed === undefined) {
    return `${file}：沒有基準，現在 ${size} bytes。先照 ${RULES}判斷內容該放哪裡，再在同一個 PR 於 ${BASELINE} 加上這一筆，PR 內文寫出理由。`;
  }
  if (size > allowed) {
    return `${file}：基準 ${allowed} bytes，現在 ${size} bytes。先照 ${RULES}判斷新內容該放哪裡。真的要加時，在同一個 PR 調高 ${BASELINE}，PR 內文寫出理由。`;
  }
  if (size < allowed) return `${file}：基準 ${allowed} bytes，現在 ${size} bytes。在同一個 PR 把 ${BASELINE} 的基準調低到 ${size}。`;
  return undefined;
}

export function docSizeProblems(baseline: Sizes, sizes: Sizes): string[] {
  const files = [...new Set([...Object.keys(baseline), ...Object.keys(sizes)])].sort();
  const problems = files.flatMap((file) => problemFor(file, baseline[file], sizes[file]) ?? []);
  const agents = sizes[AGENTS_MD];
  if (agents !== undefined && agents > AGENTS_MD_LIMIT) {
    problems.push(
      `${AGENTS_MD}：上限 ${AGENTS_MD_LIMIT} bytes，現在 ${agents} bytes。Antigravity 會截斷超過的部分，調高基準也不能超過。照 ${RULES}把內容搬到其他地方。`,
    );
  }
  return problems;
}

function guideSizes(): Sizes {
  const files = execFileSync("git", ["ls-files", "--cached", "--others", "--exclude-standard"], { encoding: "utf8" })
    .split(/\r?\n/)
    .filter(isGuide)
    .sort();
  const sizes: Sizes = {};
  for (const file of files) {
    try {
      sizes[file] = readFileSync(file).length;
    } catch (err) {
      if ((err as NodeJS.ErrnoException).code !== "ENOENT") throw err;
    }
  }
  return sizes;
}

function main() {
  const baseline: Sizes = JSON.parse(readFileSync(BASELINE, "utf8"));
  const problems = docSizeProblems(baseline, guideSizes());
  if (problems.length > 0) {
    console.error(`指引的大小和 ${BASELINE} 不符：\n${problems.join("\n")}`);
    process.exit(1);
  }
  console.log(`指引 ${Object.keys(baseline).length} 份，大小都和基準相同。`);
}

if (import.meta.main) main();
