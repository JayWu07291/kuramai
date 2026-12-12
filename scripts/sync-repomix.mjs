#!/usr/bin/env node
import crypto from "node:crypto";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";

const PINNED_REPOMIX_VERSION = "1.19.0";
const GIT_CONFIG_KEY = "kuramai.repomixOutput";
const FIXED_PARTS = 3;
const MAX_PART_BYTES = 380 * 1024;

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

function derivePartPaths(baseOutputPath) {
  const parsed = path.parse(baseOutputPath);
  const paths = [];
  for (let i = 1; i <= FIXED_PARTS; i += 1) {
    paths.push(path.join(parsed.dir, `${parsed.name}-${i}${parsed.ext}`));
  }
  return paths;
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

function scanMarkdownLines(content, onLine) {
  const lines = content.split(/\r?\n/);
  const state = { inFence: false, fenceChar: "", fenceLen: 0, openLine: 0 };
  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i];
    if (onLine) {
      onLine(line, i, state.inFence);
    }
    if (!state.inFence) {
      const m = line.match(/^[ ]{0,3}(`{3,}|~{3,})(.*)$/);
      if (m && !(m[1][0] === "`" && m[2].includes("`"))) {
        state.inFence = true;
        state.fenceChar = m[1][0];
        state.fenceLen = m[1].length;
        state.openLine = i + 1;
      }
    } else {
      const m = line.match(/^[ ]{0,3}(`{3,}|~{3,})[ \t]*$/);
      if (m && m[1][0] === state.fenceChar && m[1].length >= state.fenceLen) {
        state.inFence = false;
        state.fenceChar = "";
        state.fenceLen = 0;
      }
    }
  }
  return { lines, state };
}

function validateMarkdownFences(content) {
  const { state } = scanMarkdownLines(content);
  if (state.inFence) {
    return `Unclosed Markdown code fence opened at line ${state.openLine}`;
  }
  return null;
}

function parsePackedEntries(fullMarkdown) {
  let filesHeadingIdx = -1;
  const entryStarts = [];

  const { lines } = scanMarkdownLines(fullMarkdown, (line, idx, inFence) => {
    if (inFence) return;
    if (filesHeadingIdx === -1 && line === "# Files") {
      filesHeadingIdx = idx;
    } else if (filesHeadingIdx !== -1 && line.startsWith("## File: ")) {
      entryStarts.push(idx);
    }
  });

  if (filesHeadingIdx === -1 || entryStarts.length === 0) {
    fail("無法解析 Repomix Markdown 內的 # Files 區塊結構。", 3);
  }

  const preamble = `${lines.slice(0, filesHeadingIdx + 1).join("\n")}\n\n`;
  const entries = [];
  for (let idx = 0; idx < entryStarts.length; idx += 1) {
    const start = entryStarts[idx];
    const end = idx + 1 < entryStarts.length ? entryStarts[idx + 1] : lines.length;
    const text = lines.slice(start, end).join("\n").replace(/\n+$/, "\n");
    const filePath = lines[start].slice("## File: ".length).trim();
    entries.push({
      filePath,
      text,
      bytes: Buffer.byteLength(text, "utf8"),
    });
  }
  return { preamble, entries };
}

function partitionContiguous(entries, parts) {
  if (entries.length < parts) {
    const buckets = entries.map((e) => [e]);
    while (buckets.length < parts) {
      buckets.push([]);
    }
    return buckets;
  }

  const sizes = entries.map((e) => e.bytes);
  let lo = Math.max(...sizes);
  let hi = sizes.reduce((sum, s) => sum + s, 0);

  const canSplit = (limit) => {
    let count = 1;
    let cur = 0;
    for (const s of sizes) {
      if (s > limit) return false;
      if (cur + s > limit) {
        count += 1;
        cur = s;
      } else {
        cur += s;
      }
    }
    return count <= parts;
  };

  while (lo < hi) {
    const mid = Math.floor((lo + hi) / 2);
    if (canSplit(mid)) {
      hi = mid;
    } else {
      lo = mid + 1;
    }
  }

  const buckets = [[]];
  let cur = 0;
  for (let i = 0; i < entries.length; i += 1) {
    const entry = entries[i];
    const remainingEntries = entries.length - i;
    const remainingBuckets = parts - buckets.length;
    const mustAdvance = remainingEntries === remainingBuckets;
    const shouldAdvance =
      buckets[buckets.length - 1].length > 0 &&
      buckets.length < parts &&
      (cur + entry.bytes > lo || mustAdvance);
    if (shouldAdvance) {
      buckets.push([]);
      cur = 0;
    }
    buckets[buckets.length - 1].push(entry);
    cur += entry.bytes;
  }
  return buckets;
}

function splitMarkdownIntoParts(fullMarkdown) {
  const { preamble, entries } = parsePackedEntries(fullMarkdown);
  const buckets = partitionContiguous(entries, FIXED_PARTS);

  return buckets.map((bucket, idx) => {
    const partNum = idx + 1;
    const rangeLabel =
      bucket.length > 0
        ? `${bucket.length} files (${bucket[0].filePath} .. ${bucket[bucket.length - 1].filePath})`
        : "0 files";
    const banner = `> Split Part ${partNum}/${FIXED_PARTS} — ${rangeLabel}\n\n`;
    const body = bucket.map((e) => e.text).join("\n");
    return `${preamble}${banner}${body}`;
  });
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

function formatKB(bytes) {
  return `${(bytes / 1024).toFixed(1)} KB`;
}

function formatSummary({ status, partLabel, shortSha, bytes, tokens, hash, targetPath, reason }) {
  const parts = [`[repomix-sync] status=${status}`];
  if (partLabel) parts.push(`part=${partLabel}`);
  parts.push(`commit=${shortSha}`);
  if (reason) parts.push(`reason=${reason}`);
  if (typeof bytes === "number") {
    parts.push(`size=${bytes}B (${formatKB(bytes)})`);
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

  const baseOutputPath = resolveOutputPath(repoRoot, opts.output);
  if (!baseOutputPath) {
    fail(
      `未設定本地目標路徑，請執行：git config --local ${GIT_CONFIG_KEY} "<target-path>"`,
      4
    );
  }

  const targetPaths = derivePartPaths(baseOutputPath);

  const driveRoot = path.parse(baseOutputPath).root;
  if (!fs.existsSync(driveRoot)) {
    process.stderr.write(
      `[repomix-sync] WARN: Google Drive 磁碟未掛載（${driveRoot}），略過同步（不阻擋推送）。\n`
    );
    process.stdout.write(
      formatSummary({ status: "SKIPPED", shortSha, reason: "unmounted", targetPath: baseOutputPath })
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

    // Dynamically ensure all target output basenames are excluded inside the temp archive.
    const ignoreLines = new Set(fs.readFileSync(archivedIgnore, "utf8").split(/\r?\n/));
    const extraIgnores = [];
    for (const p of [baseOutputPath, ...targetPaths]) {
      const base = path.basename(p);
      if (base && !ignoreLines.has(base) && !ignoreLines.has(`**/${base}`)) {
        ignoreLines.add(base);
        extraIgnores.push(base, `**/${base}`);
      }
    }
    if (extraIgnores.length > 0) {
      fs.appendFileSync(archivedIgnore, `\n# Configured target outputs\n${extraIgnores.join("\n")}\n`);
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

    const fullText = fs.readFileSync(tempOutput, "utf8");
    const fullBufLen = Buffer.byteLength(fullText, "utf8");
    const fullFenceErr = validateMarkdownFences(fullText);
    if (fullFenceErr) {
      fail(`Markdown 結構檢查失敗：${fullFenceErr}`, 3);
    }

    const partTexts = splitMarkdownIntoParts(fullText);
    const partBuffers = partTexts.map((txt, idx) => {
      const partErr = validateMarkdownFences(txt);
      if (partErr) {
        fail(`拆分檔 Part ${idx + 1}/${FIXED_PARTS} 的 Markdown 結構檢查失敗：${partErr}`, 3);
      }
      return Buffer.from(txt, "utf8");
    });

    const maxKb = Math.round(MAX_PART_BYTES / 1024);
    const oversized = partBuffers
      .map((buf, idx) => ({ idx: idx + 1, bytes: buf.length }))
      .filter((item) => item.bytes > MAX_PART_BYTES);
    if (oversized.length > 0) {
      const detail = oversized
        .map((o) => `Part ${o.idx}/${FIXED_PARTS}: ${formatKB(o.bytes)}`)
        .join(", ");
      fail(
        `拆分結果超過單檔 ${maxKb} KB 上限（避免 Gemini 網頁版截斷），中止寫入：${detail}`,
        3
      );
    }

    // Verify every target file exists before writing any part so Google Drive fileIds stay intact.
    const missingTargets = targetPaths.filter((p) => !fs.existsSync(p));
    if (missingTargets.length > 0) {
      fail(
        `目標檔不存在，拒絕新建以免改變 Google Drive fileId。請先建立空檔或檢查路徑：\n${missingTargets.join("\n")}`,
        4
      );
    }

    const tokenMatch = rmCombined.match(/Total Tokens:\s*([\d,]+)\s*tokens/i);
    const totalTokensStr = tokenMatch ? tokenMatch[1] : "unknown";
    const totalTokensNum = tokenMatch ? Number.parseInt(tokenMatch[1].replace(/,/g, ""), 10) : null;

    let updatedCount = 0;
    let skippedCount = 0;
    let totalOutputBytes = 0;

    for (let i = 0; i < FIXED_PARTS; i += 1) {
      const targetPath = targetPaths[i];
      const partBuf = partBuffers[i];
      const partHash = sha256(partBuf);
      totalOutputBytes += partBuf.length;

      const partTokens =
        totalTokensNum !== null
          ? `~${Math.round((totalTokensNum * partBuf.length) / fullBufLen).toLocaleString("en-US")}`
          : "unknown";

      const summaryBase = {
        partLabel: `${i + 1}/${FIXED_PARTS}`,
        shortSha,
        bytes: partBuf.length,
        tokens: partTokens,
        hash: partHash,
        targetPath,
      };

      const prevBuf = fs.readFileSync(targetPath);
      if (sha256(prevBuf) === partHash) {
        skippedCount += 1;
        process.stdout.write(formatSummary({ status: "SKIPPED", ...summaryBase }));
      } else {
        writeInPlace(targetPath, partBuf);
        updatedCount += 1;
        process.stdout.write(formatSummary({ status: "UPDATED", ...summaryBase }));
      }
    }

    const overallStatus = updatedCount > 0 ? "UPDATED" : "SKIPPED";
    process.stdout.write(
      `[repomix-sync] status=${overallStatus} parts=${FIXED_PARTS} updated=${updatedCount} skipped=${skippedCount} commit=${shortSha} total_size=${totalOutputBytes}B (${formatKB(totalOutputBytes)}) source_tokens=${totalTokensStr}\n`
    );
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
