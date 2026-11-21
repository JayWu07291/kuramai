import { describe, expect, inject, it } from "vitest";
import { api, postJson } from "./helpers";
import { emptyLedger } from "./ledger";
import { expectSummaryIsSumOfPostings } from "./summary";

const commits = JSON.parse(inject("seedCommits")) as { commitId: string; ledgerVersion: number }[];

const MONTHS = ["2026-06", "2026-07", "2026-08", "2026-09", "2026-10", "2026-11"];

describe("種子資料", () => {
  it("每個送出依序寫入新帳本都回 200，最後的帳本版本號等於送出的數目", async () => {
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
