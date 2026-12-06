import { readFileSync } from "node:fs";
import { tryLoadEnvironments, type Environments } from "../api/environments.ts";
import { repoFiles } from "./run.ts";

export type PrivacyProblem = { file: string; line: number; rule: string };

const SKIP_FILES = new Set(["pnpm-lock.yaml", "go.sum", "tools/go.sum"]);
const SKIP_EXT = /\.(?:png|jpe?g|gif|webp|ico|svg|woff2?|ttf|otf|pdf|zip|ipa)$/i;
const SELF_TEST_FILES = new Set(["test/privacy-guard.test.ts"]);

const FORBIDDEN_TRACKED = [
  /(?:^|\/)\.dev\.vars$/,
  /(?:^|\/)\.reset\.vars$/,
  /(?:^|\/)\.reset\.op\.env$/,
  /(?:^|\/)\.environments\.local\.json$/,
  /(?:^|\/)\.env(?:\.local)?$/,
  /\.(?:pem|p12|mobileprovision|key)$/i,
];

const SAFE_WORKERS_HOSTS = new Set(["example.workers.dev", "test.workers.dev"]);
const SAFE_ACCESS_HOSTS = new Set([
  "team.cloudflareaccess.com",
  "kuramai-test.cloudflareaccess.com",
  "someone-else.cloudflareaccess.com",
  "example.cloudflareaccess.com",
]);
const SAFE_EMAIL_USERS = new Set(["me", "user", "you", "test", "example", "alice", "bob"]);
const SAFE_PATH_USERS = new Set(["user", "<user>"]);

type LineRule = { name: string; test: (line: string) => boolean };

const WORKERS_URL = /\b([a-z0-9-]+)\.([a-z0-9-]+)\.workers\.dev\b/gi;
const R2_PUBLIC_URL = /\bpub-[0-9a-f]{32}\.r2\.dev\b/i;
const ACCESS_HOST = /\b([a-z0-9-]+)\.cloudflareaccess\.com\b/gi;
const PERSONAL_EMAIL = /\b([A-Za-z0-9._%+-]+)@(?:gmail|googlemail|outlook|hotmail|live|yahoo|icloud|me|proton|protonmail)\.[A-Za-z]{2,}\b/gi;
const LOCAL_USER_PATH = /(?:[A-Za-z]:[\\/]|\/)Users[\\/]([^\\/\s"'`<>]+)/gi;
const LOCAL_DRIVE_PATH = /(?:[A-Za-z]:[\\/](?:OneDrive|GitHub|KuramaiData|LedgerData)(?:[\\/]|$)|\/home\/gh-runner\b)/i;
const SECRET_PATTERN =
  /-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----|op:\/\/[^\s"'`]+|\b(?:ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z\-_]{35}|sk-[A-Za-z0-9]{20,})\b/;

const TEXT_RULES: LineRule[] = [
  {
    name: "禁止硬編碼真實 workers.dev 網址",
    test: (line) =>
      [...line.matchAll(WORKERS_URL)].some((m) => !SAFE_WORKERS_HOSTS.has(`${m[2].toLowerCase()}.workers.dev`)),
  },
  {
    name: "禁止硬編碼公開 r2.dev 網址",
    test: (line) => R2_PUBLIC_URL.test(line),
  },
  {
    name: "禁止硬編碼真實 cloudflareaccess.com 網域",
    test: (line) => [...line.matchAll(ACCESS_HOST)].some((m) => !SAFE_ACCESS_HOSTS.has(m[0].toLowerCase())),
  },
  {
    name: "禁止寫入個人 Email 地址",
    test: (line) => [...line.matchAll(PERSONAL_EMAIL)].some((m) => !SAFE_EMAIL_USERS.has(m[1].toLowerCase())),
  },
  {
    name: "禁止寫入本機檔案路徑",
    test: (line) =>
      LOCAL_DRIVE_PATH.test(line) ||
      [...line.matchAll(LOCAL_USER_PATH)].some((m) => !SAFE_PATH_USERS.has(m[1].toLowerCase())),
  },
  {
    name: "禁止寫入私鑰、權杖或 1Password op:// 參照",
    test: (line) => SECRET_PATTERN.test(line),
  },
];

const WORKFLOW_SELF_HOSTED = /\bself-hosted\b/;
const WORKFLOW_SENSITIVE_VAR =
  /\$\{\{\s*vars\.(?:CLOUDFLARE_ACCOUNT_ID|[A-Z0-9_]*(?:URL|BUCKET|DOMAIN|TOKEN|SECRET|KEY|ID))\s*\}\}/i;

const WORKFLOW_RULES: LineRule[] = [
  {
    name: "Public Repo 的 workflow 不得使用 self-hosted runner",
    test: (line) => WORKFLOW_SELF_HOSTED.test(line),
  },
  {
    name: "workflow 的雲端識別碼與網址必須放 GitHub Secrets，不得放 vars",
    test: (line) => WORKFLOW_SENSITIVE_VAR.test(line),
  },
];

export type LocalSecret = { label: string; value: string };

export function localSecretsFrom(environments: Environments | undefined): LocalSecret[] {
  if (!environments) return [];
  const entries: LocalSecret[] = [];
  const seen = new Set<string>();
  const add = (label: string, raw: string) => {
    const value = raw.trim().toLowerCase();
    if (value.length < 6 || seen.has(value)) return;
    seen.add(value);
    entries.push({ label, value });
  };
  const teamDomain = environments.kuramai.accessTeamDomain;
  add("accessTeamDomain", teamDomain);
  const teamPrefix = teamDomain.split(".")[0];
  if (teamPrefix && !SAFE_ACCESS_HOSTS.has(teamDomain.toLowerCase())) add("accessTeamPrefix", teamPrefix);
  for (const name of ["kuramai", "kuramai-test"] as const) {
    const env = environments[name];
    add(`${name}.url`, env.url);
    const workersMatch = env.url.match(/\b[a-z0-9-]+\.([a-z0-9-]+)\.workers\.dev\b/i);
    if (workersMatch?.[1]) add(`${name}.workersSubdomain`, workersMatch[1]);
    add(`${name}.d1Id`, env.d1Id);
    add(`${name}.d1IdHex`, env.d1Id.replaceAll("-", ""));
  }
  return entries;
}

export function forbiddenTrackedFiles(files: string[]): PrivacyProblem[] {
  const problems: PrivacyProblem[] = [];
  for (const file of files) {
    if (file.startsWith(".claude/worktrees/")) continue;
    if (FORBIDDEN_TRACKED.some((rx) => rx.test(file))) {
      problems.push({ file, line: 0, rule: "禁止追蹤本機私密設定或金鑰檔案" });
    }
  }
  return problems;
}

export function textProblems(file: string, source: string, localSecrets: LocalSecret[] = []): PrivacyProblem[] {
  const problems: PrivacyProblem[] = [];
  const isWorkflow = /^\.github\/workflows\/[^/]+\.ya?ml$/.test(file);
  const skipGeneric = SELF_TEST_FILES.has(file);
  const lines = source.split(/\r?\n/);
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i];
    const lowered = line.toLowerCase();
    if (!skipGeneric) {
      for (const rule of TEXT_RULES) {
        if (rule.test(line)) problems.push({ file, line: i + 1, rule: rule.name });
      }
      if (isWorkflow) {
        for (const rule of WORKFLOW_RULES) {
          if (rule.test(line)) problems.push({ file, line: i + 1, rule: rule.name });
        }
      }
    }
    for (const secret of localSecrets) {
      if (lowered.includes(secret.value)) {
        problems.push({ file, line: i + 1, rule: `包含本機環境設定的實際值（${secret.label}）` });
      }
    }
  }
  return problems;
}

export function scannedFiles(files: string[] = repoFiles()): string[] {
  return files.filter(
    (f) => f !== "" && !f.startsWith(".claude/worktrees/") && !f.startsWith("node_modules/") && !SKIP_FILES.has(f) && !SKIP_EXT.test(f),
  );
}

export function scanRepo(files: string[], read: (file: string) => string, environments?: Environments): PrivacyProblem[] {
  const localSecrets = localSecretsFrom(environments);
  const problems = forbiddenTrackedFiles(files);
  for (const file of scannedFiles(files)) {
    let content: string;
    try {
      content = read(file);
    } catch {
      continue;
    }
    problems.push(...textProblems(file, content, localSecrets));
  }
  return problems;
}

function formatProblems(problems: PrivacyProblem[]): string {
  return problems.map((p) => `${p.line > 0 ? `${p.file}:${p.line}` : p.file}\t${p.rule}`).join("\n");
}

function main(args: string[]) {
  const localSecrets = localSecretsFrom(tryLoadEnvironments());
  if (args[0] === "--stdin") {
    const label = args[1] ?? "stdin";
    const content = readFileSync(0, "utf8");
    const problems = textProblems(label, content, localSecrets);
    if (problems.length > 0) {
      console.error(`隱私檢查失敗（ADR-0036）：\n${formatProblems(problems)}`);
      process.exit(1);
    }
    console.log(`${label} 通過隱私檢查。`);
    return;
  }
  const files = repoFiles();
  const problems = scanRepo(files, (f) => readFileSync(f, "utf8"), tryLoadEnvironments());
  if (problems.length > 0) {
    console.error(`隱私檢查失敗（ADR-0036）：\n${formatProblems(problems)}`);
    process.exit(1);
  }
  console.log(`隱私檢查通過（已掃描 ${scannedFiles(files).length} 個檔案）。`);
}

if (import.meta.main) main(process.argv.slice(2));
