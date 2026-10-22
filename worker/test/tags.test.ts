import { beforeAll, describe, expect, it } from "vitest";
import { api, bootstrap, expense, postJson } from "./helpers";

let accounts: Awaited<ReturnType<typeof bootstrap>>;
beforeAll(async () => {
  accounts = await bootstrap();
});

const tagsOf = async (): Promise<{ id: number; name: string }[]> =>
  ((await (await api("/bootstrap")).json()) as any).tags;

const tagId = async (name: string) => {
  const tag = (await tagsOf()).find((t) => t.name === name);
  if (!tag) throw new Error(`找不到標籤 ${name}`);
  return tag.id;
};

describe("標籤", () => {
  it("bootstrap 回傳標籤，預設的「非必要」排在第一個", async () => {
    const tags = await tagsOf();

    expect(tags[0]).toEqual({ id: expect.any(Number), name: "非必要" });
  });

  it("POST /api/tags 新增標籤，之後的 bootstrap 也有它", async () => {
    const res = await postJson("/tags", { name: "  旅行-東京 " });

    expect(res.status).toBe(201);
    const tag: any = await res.json();
    expect(tag).toEqual({ id: expect.any(Number), name: "旅行-東京" });
    expect(await tagsOf()).toContainEqual(tag);
  });

  it("新增同名的標籤時回傳已存在的那一個，不會新增第二個", async () => {
    const first: any = await (await postJson("/tags", { name: "聚餐" })).json();

    const again = await postJson("/tags", { name: "聚餐" });

    expect(again.status).toBe(200);
    expect(await again.json()).toEqual(first);
    expect((await tagsOf()).filter((t) => t.name === "聚餐")).toHaveLength(1);
  });

  it.each([["空白", { name: "   " }], ["不是字串", { name: 42 }], ["太長", { name: "長".repeat(31) }]])(
    "名稱%s的標籤被拒絕",
    async (_label, body) => {
      const res = await postJson("/tags", body);

      expect(res.status).toBe(400);
      expect(((await res.json()) as any).error.code).toBe("VALIDATION_ERROR");
    },
  );

  it("一筆交易可以貼多個標籤，列表查詢時附上標籤", async () => {
    const trip: any = await (await postJson("/tags", { name: "旅行-大阪" })).json();
    const optional = await tagId("非必要");

    await postJson(
      "/transactions",
      expense({ categoryId: accounts.category("周邊").id, date: "2023-05-04", tagIds: [optional, trip.id] }),
    );
    await postJson("/transactions", expense({ categoryId: accounts.category("午餐").id, date: "2023-05-03" }));

    const body: any = await (await api("/transactions?month=2023-05")).json();

    expect(body.transactions.map((t: any) => t.tags)).toEqual([
      [{ id: optional, name: "非必要" }, { id: trip.id, name: "旅行-大阪" }],
      [],
    ]);
  });

  it("新增後回傳的交易就帶有標籤", async () => {
    const optional = await tagId("非必要");

    const res = await postJson("/transactions", expense({ categoryId: accounts.category("零食").id, tagIds: [optional] }));

    expect(((await res.json()) as any).tags).toEqual([{ id: optional, name: "非必要" }]);
  });

  it("記帳時新增的標籤，之後的交易也能貼", async () => {
    const created: any = await (await postJson("/tags", { name: "生日" })).json();

    const res = await postJson(
      "/transactions",
      expense({ categoryId: accounts.category("晚餐").id, tagIds: [created.id] }),
    );

    expect(res.status).toBe(201);
    expect(((await res.json()) as any).tags).toEqual([created]);
  });

  it.each([
    ["不存在的標籤", [999999]],
    ["不是整數的標籤", ["非必要"]],
  ])("貼上%s的交易被拒絕，也不會留下交易", async (_label, tagIds) => {
    const tx = expense({ categoryId: accounts.category("午餐").id, date: "2023-04-01", tagIds });

    const res = await postJson("/transactions", tx);

    expect(res.status).toBe(400);
    expect(((await (await api("/transactions?month=2023-04")).json()) as any).transactions).toEqual([]);
  });

  it("同一個標籤重複貼只算一次", async () => {
    const optional = await tagId("非必要");

    const res = await postJson(
      "/transactions",
      expense({ categoryId: accounts.category("午餐").id, tagIds: [optional, optional] }),
    );

    expect(res.status).toBe(201);
    expect(((await res.json()) as any).tags).toEqual([{ id: optional, name: "非必要" }]);
  });
});
