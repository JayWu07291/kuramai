import { describe, expect, it } from "vitest";
import { unstable_readConfig } from "wrangler";

// `wrangler d1 create` 問要不要幫忙改設定時答 yes，會另外加一個 remote binding（#17）：
// DB 沒有 id 時部署只能沿用上一次的綁定，remote binding 會讓本機測試連到正式環境、被 Access 擋下。
const config = unstable_readConfig({ config: "wrangler.jsonc" });

describe("wrangler.jsonc 的 D1 設定", () => {
  it("只有 Worker 用的 DB 一個 binding，而且寫了 database_id", () => {
    expect(config.d1_databases.map((d) => d.binding)).toEqual(["DB"]);
    expect(config.d1_databases[0]?.database_id).toMatch(/^[0-9a-f-]{36}$/);
  });

  it("沒有連到正式環境的 remote binding", () => {
    expect(config.d1_databases.filter((d) => d.remote)).toEqual([]);
  });
});
