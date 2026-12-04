import { readFileSync } from "node:fs";
import { repoFiles } from "./run.ts";

export type Sizes = Record<string, number>;

const BASELINE = "scripts/doc-size-baseline.json";
const RULES_SECTION = "CODING_STANDARDS.md 的「Comments and docs」";
const AGENTS_MD = "AGENTS.md";
const AGENTS_MD_LIMIT = 24000;

const AGENT_DOCS_OUTSIDE_DOCS_AGENTS = new Set([AGENTS_MD, "CODING_STANDARDS.md", ".github/runner/README.md"]);

export const isAgentDoc = (path: string) => AGENT_DOCS_OUTSIDE_DOCS_AGENTS.has(path) || /^docs\/agents\/[^/]+\.md$/.test(path);

export function forbiddenInstructionFiles(files: string[]): string[] {
  const problems: string[] = [];
  for (const file of files) {
    if (file.startsWith(".claude/worktrees/")) continue;
    if (file === "CLAUDE.md" || file.endsWith("/CLAUDE.md")) {
      problems.push(`${file}：禁止建立 CLAUDE.md，統一寫在根目錄 AGENTS.md。`);
    } else if (file.endsWith("/AGENTS.md")) {
      problems.push(`${file}：禁止在子目錄建立 AGENTS.md（Antigravity 不讀子目錄規則檔）。`);
    }
  }
  return problems.sort();
}

function problemFor(file: string, allowed: number | undefined, size: number | undefined): string | undefined {
  if (size === undefined) return `${file}：基準 ${allowed} bytes，檔案已不存在。在同一個 PR 從 ${BASELINE} 刪除這一筆。`;
  if (allowed === undefined) {
    return `${file}：沒有基準，現在 ${size} bytes。先照 ${RULES_SECTION}判斷內容該放哪裡，再在同一個 PR 於 ${BASELINE} 加上這一筆，PR 內文寫出理由。`;
  }
  if (size > allowed) {
    return `${file}：基準 ${allowed} bytes，現在 ${size} bytes。先照 ${RULES_SECTION}判斷新內容該放哪裡。真的要加時，在同一個 PR 調高 ${BASELINE}，PR 內文寫出理由。`;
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
      `${AGENTS_MD}：上限 ${AGENTS_MD_LIMIT} bytes，現在 ${agents} bytes。Antigravity 會截斷超過的部分，調高基準也不能超過。照 ${RULES_SECTION}把內容搬到其他地方。`,
    );
  }
  return problems;
}

function agentDocSizes(allFiles: string[] = repoFiles()): Sizes {
  const files = allFiles.filter(isAgentDoc).sort();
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
  const files = repoFiles();
  const baseline: Sizes = JSON.parse(readFileSync(BASELINE, "utf8"));
  const problems = [...forbiddenInstructionFiles(files), ...docSizeProblems(baseline, agentDocSizes(files))];
  if (problems.length > 0) {
    console.error(`Agent 指引檢查失敗：\n${problems.join("\n")}`);
    process.exit(1);
  }
  console.log(`Agent 指引 ${Object.keys(baseline).length} 份，大小都和基準相同。`);
}

if (import.meta.main) main();
