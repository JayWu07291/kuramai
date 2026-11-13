import { env } from "cloudflare:test";
import { describe, expect, it } from "vitest";
import { NOT_WRITTEN_BY_COMMIT, TABLES, d1Columns } from "../src/tables";

// 這個測試直接讀 D1 的結構，不經過讀取端點：它比對的是資料表描述和 migration，不是 API 的行為。

/** D1 和 migration 工具自己的資料表，不是帳本的資料表。 */
const isInternal = (name: string) => name.startsWith("sqlite_") || name.startsWith("_cf_") || name === "d1_migrations";

const columnsOf = async (table: string) =>
  (await env.DB.prepare(`PRAGMA table_info(${table})`).all<{ name: string }>()).results.map((c) => c.name).sort();

describe("資料表描述", () => {
  it("每張資料表的描述和套用全部 migration 後的欄位相同", async () => {
    for (const table of TABLES) {
      expect(await columnsOf(table.name), table.name).toEqual([...d1Columns(table)].sort());
    }
  });

  it("D1 的每張資料表不是在描述裡，就是在不由送出寫入的清單裡", async () => {
    const { results } = await env.DB.prepare("SELECT name FROM sqlite_master WHERE type = 'table'").all<{ name: string }>();
    const known = new Set<string>([...TABLES.map((t) => t.name), ...NOT_WRITTEN_BY_COMMIT]);
    expect(results.map((r) => r.name).filter((n) => !isInternal(n) && !known.has(n))).toEqual([]);
  });

  it("不由送出寫入的清單中的資料表都存在，而且沒有描述", async () => {
    const descriptors = new Set<string>(TABLES.map((t) => t.name));
    for (const name of NOT_WRITTEN_BY_COMMIT) {
      expect(descriptors.has(name), name).toBe(false);
      expect((await columnsOf(name)).length, name).toBeGreaterThan(0);
    }
  });
});
