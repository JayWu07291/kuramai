#!/usr/bin/env node
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";

const PINNED_REPOMIX_VERSION = "1.19.0";
const GIT_CONFIG_KEY = "kuramai.repomixOutput";

class SyncError extends Error {
  constructor(message, exitCode = 1) {
    super(message);
    this.exitCode = exitCode;
  }
}

function fail(message, code = 1) {
  throw new SyncError(message, code);
}

function parseArgs(argv) {
  const opts = {
    commit: "HEAD",
    output: null,
  };
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === "--commit") {
      opts.commit = argv[++i];
      if (!opts.commit) fail("--commit requires a value");
    } else if (arg === "--output") {
      opts.output = argv[++i];
      if (!opts.output) fail("--output requires a value");
    } else if (arg === "-h" || arg === "--help") {
      process.stdout.write(
        "Usage: node scripts/sync-repomix.mjs [--commit <ref>] [--output <path>]\n"
      );
      process.exit(0);
    } else {
      fail(`Unknown argument: ${arg}`);
    }
  }
  return opts;
}

function run(cmd, args, options = {}) {
  const res = spawnSync(cmd, args, {
    encoding: "utf8",
    maxBuffer: 64 * 1024 * 1024,
    ...options,
  });
  if (res.error) {
    return { status: -1, stdout: "", stderr: String(res.error.message || res.error) };
  }
  return res;
}

function formatSpawnError(res) {
  if (res.error) {
    return res.error.message || String(res.error);
  }
  return (res.stderr || "").toString("utf8").trim();
}

function combineOutput(res) {
  return `${res.stdout || ""}\n${res.stderr || ""}`;
}

function runRepomix(args, cwd) {
  // On Windows, repomix is installed as a .cmd shim (e.g. via pnpm/npm).
  // Invoke cmd.exe directly with shell: false to avoid Node DEP0190 warnings.
  if (process.platform === "win32") {
    const comspec = process.env.ComSpec || "cmd.exe";
    return run(comspec, ["/d", "/s", "/c", "repomix", ...args], { cwd });
  }
  return run("repomix", args, { cwd });
}

function getRepoRoot() {
  const res = run("git", ["rev-parse", "--show-toplevel"]);
  if (res.status !== 0) {
    fail(`Not inside a Git repository: ${res.stderr.trim()}`);
  }
  return path.resolve(res.stdout.trim());
}

function resolveCommit(repoRoot, ref) {
  const res = run("git", ["-C", repoRoot, "rev-parse", "--verify", `${ref}^{commit}`]);
  if (res.status !== 0) {
    fail(`Cannot resolve commit "${ref}": ${res.stderr.trim()}`);
  }
  return res.stdout.trim();
}

function resolveOutputPath(repoRoot, explicitOutput) {
  if (explicitOutput) {
    return path.resolve(explicitOutput);
  }
  const res = run("git", ["-C", repoRoot, "config", "--local", "--get", GIT_CONFIG_KEY]);
  if (res.status !== 0 || !res.stdout.trim()) {
    return null;
  }
  return path.resolve(res.stdout.trim());
}

function checkTools() {
  const rmVer = runRepomix(["--version"], process.cwd());
  if (rmVer.status !== 0) {
    fail(
      `repomix not found or failed (${rmVer.stderr.trim()}). Install pinned version: pnpm add -g repomix@${PINNED_REPOMIX_VERSION}`
    );
  }
  const actualVersion = rmVer.stdout.trim();
  if (actualVersion !== PINNED_REPOMIX_VERSION) {
    fail(
      `repomix version mismatch: expected ${PINNED_REPOMIX_VERSION}, got ${actualVersion}. Run: pnpm add -g repomix@${PINNED_REPOMIX_VERSION}`
    );
  }

  const glVer = run("gitleaks", ["version"]);
  if (glVer.status !== 0) {
    fail(`gitleaks not found or failed (${glVer.stderr.trim()}). Secret scanning cannot be skipped.`);
  }
}

function extractCommitArchive(repoRoot, fullSha, archiveDir) {
  const arch = spawnSync("git", ["-C", repoRoot, "archive", "--format=tar", fullSha], {
    maxBuffer: 256 * 1024 * 1024,
  });
  if (arch.error || arch.status !== 0) {
    fail(`git archive failed for ${fullSha}: ${formatSpawnError(arch)}`);
  }
  const untar = spawnSync("tar", ["-x"], {
    cwd: archiveDir,
    input: arch.stdout,
    maxBuffer: 16 * 1024 * 1024,
  });
  if (untar.error || untar.status !== 0) {
    fail(`tar extract failed: ${formatSpawnError(untar)}`);
  }
}

function validateMarkdownFences(content) {
  let inFence = false;
  let fenceChar = "";
  let fenceLen = 0;
  let openLine = 0;
  const lines = content.split(/\r?\n/);
  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i];
    if (!inFence) {
      const m = line.match(/^[ ]{0,3}(`{3,}|~{3,})(.*)$/);
      if (m) {
        if (m[1][0] === "`" && m[2].includes("`")) {
          continue;
        }
        inFence = true;
        fenceChar = m[1][0];
        fenceLen = m[1].length;
        openLine = i + 1;
      }
    } else {
      const m = line.match(/^[ ]{0,3}(`{3,}|~{3,})[ \t]*$/);
      if (m && m[1][0] === fenceChar && m[1].length >= fenceLen) {
        inFence = false;
        fenceChar = "";
        fenceLen = 0;
      }
    }
  }
  if (inFence) {
    return `Unclosed Markdown code fence opened at line ${openLine}`;
  }
  return null;
}

function sha256(buf) {
  return crypto.createHash("sha256").update(buf).digest("hex");
}

function writeInPlace(targetPath, dataBuf) {
  const fd = fs.openSync(targetPath, "r+");
  try {
    fs.ftruncateSync(fd, 0);
    let offset = 0;
    while (offset < dataBuf.length) {
      offset += fs.writeSync(fd, dataBuf, offset, dataBuf.length - offset, offset);
    }
    fs.fsyncSync(fd);
  } finally {
    fs.closeSync(fd);
  }
}

function formatSummary({ status, shortSha, bytes, tokens, hash, targetPath, reason }) {
  const parts = [`[repomix-sync] status=${status}`, `commit=${shortSha}`];
  if (reason) parts.push(`reason=${reason}`);
  if (typeof bytes === "number") {
    parts.push(`size=${bytes}B (${(bytes / 1024).toFixed(1)} KB)`);
  }
  if (tokens) parts.push(`tokens=${tokens}`);
  if (hash) parts.push(`sha256=${hash.slice(0, 12)}`);
  if (targetPath) parts.push(`path=${targetPath}`);
  return `${parts.join(" ")}\n`;
}

function main() {
  const opts = parseArgs(process.argv.slice(2));
  const repoRoot = getRepoRoot();
  const fullSha = resolveCommit(repoRoot, opts.commit);
  const shortSha = fullSha.slice(0, 7);

  const targetPath = resolveOutputPath(repoRoot, opts.output);
  if (!targetPath) {
    fail(
      `未設定本地目標路徑，請執行：git config --local ${GIT_CONFIG_KEY} "<target-path>"`,
      4
    );
  }

  const driveRoot = path.parse(targetPath).root;
  if (!fs.existsSync(driveRoot)) {
    process.stderr.write(
      `[repomix-sync] WARN: Google Drive 磁碟未掛載（${driveRoot}），略過同步（不阻擋推送）。\n`
    );
    process.stdout.write(
      formatSummary({ status: "SKIPPED", shortSha, reason: "unmounted", targetPath })
    );
    return;
  }

  checkTools();

  const tempRoot = fs.mkdtempSync(path.join(os.tmpdir(), "kuramai-repomix-"));
  const archiveDir = path.join(tempRoot, "src");
  const tempOutput = path.join(tempRoot, "output.md");

  try {
    fs.mkdirSync(archiveDir, { recursive: true });
    extractCommitArchive(repoRoot, fullSha, archiveDir);

    // Strictly use config files committed inside the target commit archive (never working tree).
    const archivedRepomixCfg = path.join(archiveDir, "repomix.config.json");
    const archivedIgnore = path.join(archiveDir, ".repomixignore");
    if (!fs.existsSync(archivedRepomixCfg) || !fs.existsSync(archivedIgnore)) {
      fail("目標 commit 缺少 repomix.config.json 或 .repomixignore，中止同步。", 3);
    }

    // Layer 1: Gitleaks hard-block on the clean archived commit.
    const archivedGitleaksCfg = path.join(archiveDir, ".gitleaks.toml");
    const glArgs = ["dir", "--no-banner", "--redact", "-v"];
    if (fs.existsSync(archivedGitleaksCfg)) {
      glArgs.push("--config", ".gitleaks.toml");
    }
    glArgs.push(".");
    const glRes = run("gitleaks", glArgs, { cwd: archiveDir });
    if (glRes.status !== 0) {
      fail(`Gitleaks 掃描偵測到疑似機密，中止同步與寫入：\n${combineOutput(glRes).trim()}`, 2);
    }

    // Dynamically ensure the configured target output filename is excluded inside the temp archive.
    const targetBasename = path.basename(targetPath);
    const ignoreLines = fs.readFileSync(archivedIgnore, "utf8").split(/\r?\n/);
    if (targetBasename && !ignoreLines.includes(targetBasename) && !ignoreLines.includes(`**/${targetBasename}`)) {
      fs.appendFileSync(archivedIgnore, `\n# Configured target output\n${targetBasename}\n**/${targetBasename}\n`);
    }

    // Layer 2: Repomix (pinned version) + strict Secretlint verification.
    // Use purely relative paths so Windows .cmd shell quoting is immune to spaces/Unicode.
    const rmArgs = ["-c", "repomix.config.json", "-o", "../output.md", "."];
    const rmRes = runRepomix(rmArgs, archiveDir);
    const rmCombined = combineOutput(rmRes);
    if (rmRes.status !== 0) {
      fail(`Repomix 執行失敗（exit ${rmRes.status}）：\n${rmCombined.trim()}`, 3);
    }

    const suspiciousDetected = /suspicious file\(s\) detected/i.test(rmCombined);
    const explicitlyClean = /No suspicious files detected/i.test(rmCombined);
    if (suspiciousDetected || !explicitlyClean) {
      fail(
        `Repomix 安全檢查偵測到疑似機密或未通過驗證（硬阻斷，未寫入目標檔）：\n${rmCombined.trim()}`,
        3
      );
    }

    if (!fs.existsSync(tempOutput)) {
      fail(`Repomix 未產出暫存檔：${tempOutput}`, 3);
    }

    const nextBuf = fs.readFileSync(tempOutput);
    const fenceErr = validateMarkdownFences(nextBuf.toString("utf8"));
    if (fenceErr) {
      fail(`Markdown 結構檢查失敗：${fenceErr}`, 3);
    }

    if (!fs.existsSync(targetPath)) {
      fail(
        `目標檔不存在，拒絕新建以免改變 Google Drive fileId。請先建立目標空檔或檢查路徑：${targetPath}`,
        4
      );
    }

    const tokenMatch = rmCombined.match(/Total Tokens:\s*([\d,]+)\s*tokens/i);
    const tokens = tokenMatch ? tokenMatch[1] : "unknown";
    const nextHash = sha256(nextBuf);
    const summaryBase = {
      shortSha,
      bytes: nextBuf.length,
      tokens,
      hash: nextHash,
      targetPath,
    };

    const prevBuf = fs.readFileSync(targetPath);
    if (sha256(prevBuf) === nextHash) {
      process.stdout.write(formatSummary({ status: "SKIPPED", ...summaryBase }));
      return;
    }

    writeInPlace(targetPath, nextBuf);
    process.stdout.write(formatSummary({ status: "UPDATED", ...summaryBase }));
  } finally {
    fs.rmSync(tempRoot, { recursive: true, force: true });
  }
}

try {
  main();
} catch (err) {
  if (err instanceof SyncError) {
    process.stderr.write(`[repomix-sync] ERROR: ${err.message}\n`);
    process.exit(err.exitCode);
  }
  process.stderr.write(`[repomix-sync] ERROR: ${err instanceof Error ? err.message : String(err)}\n`);
  process.exit(1);
}
