import { beforeAll, describe, expect, it } from "vitest";
import { api, bootstrap, expense, postJson } from "./helpers";

let accounts: Awaited<ReturnType<typeof bootstrap>>;
beforeAll(async () => {
  accounts = await bootstrap();
});

const patch = (id: number, body: unknown) =>
  api(`/accounts/${id}`, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

const remove = (id: number) => api(`/accounts/${id}`, { method: "DELETE" });

const errorCode = async (res: Response) => ((await res.json()) as any).error.code;

/** 每個測試用自己新增的小類，名稱不會和其他測試撞到。 */
async function newCategory(group = "飲食", overrides: Record<string, unknown> = {}): Promise<any> {
  const res = await postJson("/accounts", {
    type: "expense",
    parentId: accounts.group(group).id,
    name: `小類${crypto.randomUUID().slice(0, 6)}`,
    icon: "coffee",
    color: "#3f6fa3",
    ...overrides,
  });
  expect(res.status).toBe(201);
  return res.json();
}

/** 記帳頁的圖示格：bootstrap 裡某個大類底下的小類。 */
async function gridOf(group: string): Promise<any[]> {
  const body: any = await (await api("/bootstrap")).json();
  return body.expenseGroups.find((g: any) => g.name === group).categories;
}

async function record(tx: Record<string, unknown>) {
  const res = await postJson("/transactions", tx);
  expect(res.status).toBe(201);
}

describe("POST /api/accounts（小類）", () => {
  it("新增的小類馬上出現在記帳頁的圖示格，排在最後，圖示和顏色正確", async () => {
    const created = await newCategory("飲食", { name: "  早午餐  ", icon: "coffee", color: "#3F6FA3" });

    expect(created).toMatchObject({
      name: "早午餐", icon: "coffee", color: "#3f6fa3", groupId: accounts.group("飲食").id, isSystem: false, archived: false,
    });
    expect((await gridOf("飲食")).at(-1)).toMatchObject({ id: created.id, name: "早午餐", icon: "coffee", color: "#3f6fa3" });
  });

  it("新增的小類可以拿來記帳", async () => {
    const created = await newCategory();

    await record(expense({ categoryId: created.id }));
  });

  it.each([
    [{ name: "" }],
    [{ name: "超".repeat(13) }],
    [{ icon: "not-an-icon" }],
    [{ color: "red" }],
    [{ color: "#12345" }],
    [{ parentId: "1" }],
  ])("%j 被拒絕", async (overrides) => {
    const res = await postJson("/accounts", {
      type: "expense", parentId: accounts.group("飲食").id, name: "可以的名字", icon: "coffee", color: "#3f6fa3", ...overrides,
    });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });

  it("和其他小類同名時被拒絕，不同大類也一樣", async () => {
    const res = await postJson("/accounts", {
      type: "expense", parentId: accounts.group("娛樂").id, name: "午餐", icon: "coffee", color: "#3f6fa3",
    });

    expect(res.status).toBe(409);
    expect(await errorCode(res)).toBe("DUPLICATE_CATEGORY_NAME");
  });

  it("不能新增大類", async () => {
    const res = await postJson("/accounts", { type: "expense", name: "寵物", icon: "coffee", color: "#3f6fa3" });

    expect(res.status).toBe(403);
    expect(await errorCode(res)).toBe("FIXED_GROUP");
  });

  it("parentId 不是大類時被拒絕", async () => {
    const res = await postJson("/accounts", {
      type: "expense", parentId: accounts.category("午餐").id, name: "三層", icon: "coffee", color: "#3f6fa3",
    });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("INVALID_GROUP");
  });
});

describe("PATCH /api/accounts/:id（小類）", () => {
  it("改名、圖示和顏色後，記帳頁和舊交易都用新的", async () => {
    const created = await newCategory();
    const tx = expense({ categoryId: created.id });
    await record(tx);

    const res = await patch(created.id, { name: "改過的小類", icon: "gift", color: "#b5577a" });

    expect(res.status).toBe(200);
    expect(await res.json()).toMatchObject({ name: "改過的小類", icon: "gift", color: "#b5577a" });
    expect((await gridOf("飲食")).find((c) => c.id === created.id)).toMatchObject({ name: "改過的小類", icon: "gift" });
    const stored: any = await (await api(`/transactions/${tx.id}`)).json();
    expect(stored.category).toMatchObject({ name: "改過的小類", icon: "gift", color: "#b5577a" });
  });

  it("調整順序後，記帳頁的圖示格照新順序排列", async () => {
    const a = await newCategory("學習");
    const b = await newCategory("學習");
    const before = (await gridOf("學習")).map((c) => c.id);

    const res = await patch(b.id, { position: 0 });

    expect(res.status).toBe(200);
    expect((await gridOf("學習")).map((c) => c.id)).toEqual([b.id, ...before.filter((id) => id !== b.id)]);
    expect((await gridOf("學習")).map((c) => c.id).indexOf(a.id)).toBe(before.indexOf(a.id) + 1);
  });

  it("排到超過最後一個的位置時排在最後", async () => {
    const a = await newCategory("健康");
    await newCategory("健康");

    await patch(a.id, { position: 99 });

    expect((await gridOf("健康")).at(-1).id).toBe(a.id);
  });

  it("系統小類一直排在最後", async () => {
    const created = await newCategory("其他");

    await patch(created.id, { position: 99 });

    const grid = await gridOf("其他");
    expect(grid.at(-1)).toMatchObject({ isSystem: true });
    expect(grid.at(-2).id).toBe(created.id);
  });

  it("搬到別的大類後排在新大類的最後，舊交易照常顯示，彙總也正確", async () => {
    const created = await newCategory("飲食");
    const tx = expense({ categoryId: created.id, date: "2021-04-10", amount: 333 });
    await record(tx);
    const before: any = await (await api("/summary?month=2021-04")).json();

    const res = await patch(created.id, { parentId: accounts.group("交通").id });

    expect(res.status).toBe(200);
    expect(((await res.json()) as any).groupId).toBe(accounts.group("交通").id);
    expect((await gridOf("飲食")).map((c) => c.id)).not.toContain(created.id);
    expect((await gridOf("交通")).at(-1).id).toBe(created.id);
    const month: any = await (await api("/transactions?month=2021-04")).json();
    expect(month.transactions.find((t: any) => t.id === tx.id).category.id).toBe(created.id);
    expect(await (await api("/summary?month=2021-04")).json()).toEqual(before);
    expect(before.expense).toBe(333);
  });

  it("搬到不是大類的帳戶時被拒絕", async () => {
    const created = await newCategory();

    const res = await patch(created.id, { parentId: accounts.paymentAccount("郵局").id });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("INVALID_GROUP");
  });

  it("封存的小類不出現在記帳頁，舊交易照常顯示", async () => {
    const created = await newCategory();
    const tx = expense({ categoryId: created.id, date: "2021-05-02" });
    await record(tx);

    const res = await patch(created.id, { archived: true });

    expect(res.status).toBe(200);
    expect(((await res.json()) as any).archived).toBe(true);
    expect((await gridOf("飲食")).map((c) => c.id)).not.toContain(created.id);
    const month: any = await (await api("/transactions?month=2021-05")).json();
    expect(month.transactions.find((t: any) => t.id === tx.id).category).toMatchObject({ id: created.id, name: created.name });
  });

  it("封存的小類不能拿來記新交易，但上面的舊交易仍然可以修改", async () => {
    const created = await newCategory();
    const tx = expense({ categoryId: created.id });
    await record(tx);
    await patch(created.id, { archived: true });

    const fresh = await postJson("/transactions", expense({ categoryId: created.id }));
    const edited = await api(`/transactions/${tx.id}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ version: 1, note: "補上備註", categoryId: created.id }),
    });

    expect(fresh.status).toBe(400);
    expect(await errorCode(fresh)).toBe("INVALID_CATEGORY");
    expect(edited.status).toBe(200);
    expect(((await edited.json()) as any).category.id).toBe(created.id);
  });

  it("修改舊交易時不能改成另一個封存的小類", async () => {
    const archived = await newCategory();
    await patch(archived.id, { archived: true });
    const tx = expense({ categoryId: accounts.category("午餐").id });
    await record(tx);

    const res = await api(`/transactions/${tx.id}`, {
      method: "PATCH",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ version: 1, categoryId: archived.id }),
    });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("INVALID_CATEGORY");
  });

  it("取消封存後又出現在記帳頁", async () => {
    const created = await newCategory();
    await patch(created.id, { archived: true });

    await patch(created.id, { archived: false });

    expect((await gridOf("飲食")).map((c) => c.id)).toContain(created.id);
  });

  it("取消封存後排在大類裡一般小類的最後，系統小類之前", async () => {
    const created = await newCategory("其他");
    await newCategory("其他");
    await patch(created.id, { archived: true });

    await patch(created.id, { archived: false });

    const grid = await gridOf("其他");
    expect(grid.at(-2).id).toBe(created.id);
    expect(grid.at(-1)).toMatchObject({ isSystem: true });
  });

  it("改成和其他小類同名時被拒絕", async () => {
    const created = await newCategory();

    const res = await patch(created.id, { name: "晚餐" });

    expect(res.status).toBe(409);
    expect(await errorCode(res)).toBe("DUPLICATE_CATEGORY_NAME");
  });

  it("不能封存系統小類", async () => {
    const res = await patch(accounts.category("未記錄的現金支出").id, { archived: true });

    expect(res.status).toBe(403);
    expect(await errorCode(res)).toBe("SYSTEM_CATEGORY");
    expect((await gridOf("其他")).map((c) => c.name)).toContain("未記錄的現金支出");
  });

  it("不能修改或封存大類", async () => {
    const res = await patch(accounts.group("飲食").id, { archived: true });

    expect(res.status).toBe(403);
    expect(await errorCode(res)).toBe("FIXED_GROUP");
  });

  it("付款帳戶不能改小類的欄位", async () => {
    const res = await patch(accounts.paymentAccount("郵局").id, { icon: "coffee" });

    expect(res.status).toBe(400);
    expect(await errorCode(res)).toBe("VALIDATION_ERROR");
  });

  it.each([[{ icon: "nope" }], [{ color: "#zzzzzz" }], [{ position: -1 }], [{ position: 1.5 }], [{ parentId: null }]])(
    "%j 被拒絕",
    async (body) => {
      const created = await newCategory();

      const res = await patch(created.id, body);

      expect(res.status).toBe(400);
      expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    },
  );
});

describe("DELETE /api/accounts/:id", () => {
  it("不能刪除大類", async () => {
    const res = await remove(accounts.group("飲食").id);

    expect(res.status).toBe(403);
    expect(await errorCode(res)).toBe("FIXED_GROUP");
  });

  it("不能刪除系統小類", async () => {
    const res = await remove(accounts.category("未記錄的現金支出").id);

    expect(res.status).toBe(403);
    expect(await errorCode(res)).toBe("SYSTEM_CATEGORY");
  });

  it("小類和付款帳戶不能刪除，要改用封存", async () => {
    const created = await newCategory();

    const res = await remove(created.id);

    expect(res.status).toBe(409);
    expect(await errorCode(res)).toBe("ARCHIVE_INSTEAD");
    expect((await gridOf("飲食")).map((c) => c.id)).toContain(created.id);
  });
});

describe("GET /api/accounts/categories", () => {
  it("列出每個大類和底下所有小類，包含封存的和系統小類", async () => {
    const created = await newCategory("數位");
    await patch(created.id, { archived: true });

    const res = await api("/accounts/categories");

    expect(res.status).toBe(200);
    const { groups }: any = await res.json();
    expect(groups.map((g: any) => g.name)).toEqual(["飲食", "消費", "娛樂", "交通", "生活", "學習", "健康", "數位", "其他"]);
    const digital = groups.find((g: any) => g.name === "數位");
    expect(digital.categories.find((c: any) => c.id === created.id)).toMatchObject({ archived: true, groupId: digital.id });
    const other = groups.find((g: any) => g.name === "其他");
    expect(other.categories.find((c: any) => c.name === "未記錄的現金支出")).toMatchObject({ isSystem: true, archived: false });
  });
});
