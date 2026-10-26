import { env } from "cloudflare:test";
import { beforeAll, describe, expect, it } from "vitest";
import { fillPendingEstimates } from "../src/fx";
import { bootstrap, expense, postJson } from "./helpers";

let accounts: Awaited<ReturnType<typeof bootstrap>>;
beforeAll(async () => {
  accounts = await bootstrap();
});

/** 包一層 D1：加總每個語句回報的 rows_read，就是 D1 計費看的讀取量。 */
function countingDb(db: D1Database) {
  const meter = { rowsRead: 0, reported: false };
  const record = (meta: D1Meta | undefined) => {
    if (typeof meta?.rows_read !== "number") return;
    meter.reported = true;
    meter.rowsRead += meta.rows_read;
  };
  const wrap = (stmt: D1PreparedStatement): D1PreparedStatement =>
    new Proxy(stmt, {
      get(target, prop) {
        if (prop === "bind") return (...values: unknown[]) => wrap(target.bind(...values));
        if (prop === "all" || prop === "run")
          return async () => {
            const result = await target[prop]();
            record(result.meta);
            return result;
          };
        const value = Reflect.get(target, prop);
        return typeof value === "function" ? value.bind(target) : value;
      },
    });
  const counted = new Proxy(db, {
    get(target, prop) {
      if (prop === "prepare") return (sql: string) => wrap(target.prepare(sql));
      if (prop === "batch")
        return async (statements: D1PreparedStatement[]) => {
          const results = await target.batch(statements);
          for (const result of results) record(result.meta);
          return results;
        };
      const value = Reflect.get(target, prop);
      return typeof value === "function" ? value.bind(target) : value;
    },
  });
  return { db: counted, meter };
}

async function recordExpenses(count: number) {
  for (let i = 0; i < count; i++) {
    const res = await postJson("/transactions", expense({ categoryId: accounts.category("午餐").id, date: "2023-03-01" }));
    expect(res.status).toBe(201);
  }
}

async function rowsReadByFill() {
  const { db, meter } = countingDb(env.DB);
  await fillPendingEstimates(db);
  expect(meter.reported).toBe(true);
  return meter.rowsRead;
}

describe("讀取前補算估算（#64）", () => {
  it("沒有待補算的估算時，讀取量不隨交易筆數增加", async () => {
    await recordExpenses(5);
    const before = await rowsReadByFill();

    await recordExpenses(30);

    expect(await rowsReadByFill()).toBe(before);
  });
});
