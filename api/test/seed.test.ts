import { describe, expect, inject, it } from "vitest";
import { api, postJson } from "./helpers";
import { emptyLedger } from "./ledger";
import { expectSummaryIsSumOfPostings } from "./summary";

// 種子資料的送出（#208）：vitest.config.ts 執行 `go run ./cmd/seed`（今天固定是 2026-11-12），用 provide 傳進來。
// 重設指令把同樣的送出依序送進剛套用完 migration 的 D1，這裡用同一條路徑走一次。
const commits = JSON.parse(inject("seedCommits")) as { commitId: string; ledgerVersion: number }[];

/** 種子資料涵蓋的月份：今天所在的月份和之前 5 個月（seed.Months）。 */
const MONTHS = ["2026-06", "2026-07", "2026-08", "2026-09", "2026-10", "2026-11"];

describe("種子資料", () => {
  it("每個送出依序寫入新帳本都回 200，最後的帳本版本號等於送出的數目", async () => {
    // 第 1 個放設定和開帳，之後每週 1 個：2026-06 到 2026-10 各 4 週，2026-11 到 12 日是 2 週。
    expect(commits).toHaveLength(23);
    await emptyLedger();
    for (const [i, commit] of commits.entries()) {
      const res = await postJson("/commit", commit);
      if (res.status !== 200) expect.fail(`第 ${i + 1} 個送出回 ${res.status}：${await res.text()}`);
    }
    const res = await api("/monthly-summary?month=2026-11");
    expect(((await res.json()) as { ledgerVersion: number }).ledgerVersion).toBe(commits.length);
    await expectSummaryIsSumOfPostings(...MONTHS);
  });
});
