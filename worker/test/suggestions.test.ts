import { env } from "cloudflare:test";
import { beforeAll, describe, expect, it } from "vitest";
import { api, bootstrap, expense, income, postJson } from "./helpers";

let accounts: Awaited<ReturnType<typeof bootstrap>>;
beforeAll(async () => {
  accounts = await bootstrap();
});

/** 台灣時間 n 天前的交易日。 */
const daysAgo = (n: number) => new Date(Date.now() + 8 * 3600_000 - n * 86400_000).toISOString().slice(0, 10);

const suggestionsOf = async (categoryId: number): Promise<any> =>
  (await api(`/suggestions?category=${categoryId}`)).json();

const quickItems = async (categoryId: number) =>
  ((await suggestionsOf(categoryId)).quick as any[]).map((s) => s.item);

const putJson = (path: string, body: unknown) =>
  api(path, { method: "PUT", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

/** 依序新增交易；後面的建立時間比較晚。 */
async function record(...txs: Record<string, unknown>[]) {
  for (const tx of txs) {
    const res = await postJson("/transactions", tx);
    if (!res.ok) throw new Error(`新增交易失敗：${await res.text()}`);
  }
}

describe("GET /api/suggestions：常用品項的排序", () => {
  it("依最近 90 天的使用次數排序", async () => {
    const id = accounts.category("早餐").id;
    const at = (item: string, n = 1) => expense({ categoryId: id, item, date: daysAgo(n) });
    await record(at("美而美"), at("麥當勞"), at("麥當勞"), at("麥當勞"), at("全家"), at("全家"));

    expect(await quickItems(id)).toEqual(["麥當勞", "全家", "美而美"]);
  });

  it("次數相同時，最近用過的排前面", async () => {
    const id = accounts.category("宵夜").id;
    const at = (item: string) => expense({ categoryId: id, item, date: daysAgo(3) });
    await record(at("鹹酥雞"), at("滷味"), at("麻辣燙"), at("滷味"), at("鹹酥雞"));

    // 鹹酥雞、滷味各 2 次，鹹酥雞較晚用過。
    expect(await quickItems(id)).toEqual(["鹹酥雞", "滷味", "麻辣燙"]);
  });

  it("超過 90 天沒用的品項不在常用品項列，但會出現在「更多」裡", async () => {
    const id = accounts.category("飲料").id;
    await record(
      expense({ categoryId: id, item: "五十嵐", date: daysAgo(120) }),
      expense({ categoryId: id, item: "五十嵐", date: daysAgo(100) }),
      expense({ categoryId: id, item: "清心", date: daysAgo(89) }),
    );

    const body = await suggestionsOf(id);

    expect(body.quick.map((s: any) => s.item)).toEqual(["清心"]);
    expect(body.items.map((s: any) => s.item)).toEqual(["清心", "五十嵐"]);
  });

  it("常用品項最多 5 個，「更多」列出全部", async () => {
    const id = accounts.category("零食").id;
    const names = ["一", "二", "三", "四", "五", "六"];
    await record(...names.map((item) => expense({ categoryId: id, item, date: daysAgo(1) })));

    const body = await suggestionsOf(id);

    expect(body.quick).toHaveLength(5);
    expect(body.items).toHaveLength(6);
  });

  it("只列這個小類的品項，品項是小類名（沒填品項）的交易不列出", async () => {
    const id = accounts.category("衣物").id;
    await record(
      expense({ categoryId: id, item: "UNIQLO", date: daysAgo(1) }),
      expense({ categoryId: id, item: "衣物", date: daysAgo(1) }),
      expense({ categoryId: accounts.category("3C").id, item: "原價屋", date: daysAgo(1) }),
    );

    expect(await quickItems(id)).toEqual(["UNIQLO"]);
  });

  it("收入小類也有常用品項", async () => {
    const id = accounts.incomeCategory("獎學金").id;
    await record(income({ categoryId: id, item: "書卷獎", date: daysAgo(10) }));

    expect(await quickItems(id)).toEqual(["書卷獎"]);
  });

  it.each([
    ["不是數字", "abc"],
    ["不存在", "999999"],
    ["是大類", () => String(accounts.group("飲食").id)],
  ])("小類%s時回 400", async (_label, category) => {
    const value = typeof category === "function" ? category() : category;

    const res = await api(`/suggestions?category=${value}`);

    expect(res.status).toBe(400);
  });
});

describe("隱藏品項", () => {
  it("隱藏的品項不在常用品項列但留在「更多」，取消隱藏後恢復", async () => {
    const id = accounts.category("書籍").id;
    await record(
      expense({ categoryId: id, item: "誠品", date: daysAgo(2) }),
      expense({ categoryId: id, item: "博客來", date: daysAgo(1) }),
    );

    const hide = await putJson("/item-preferences", { categoryId: id, item: "誠品", hidden: true });

    expect(hide.status).toBe(200);
    expect(await hide.json()).toEqual({ categoryId: id, item: "誠品", hidden: true });
    const hidden = await suggestionsOf(id);
    expect(hidden.quick.map((s: any) => s.item)).toEqual(["博客來"]);
    expect(hidden.items.map((s: any) => [s.item, s.hidden])).toEqual([["博客來", false], ["誠品", true]]);

    await putJson("/item-preferences", { categoryId: id, item: "誠品", hidden: false });

    expect(await quickItems(id)).toEqual(["博客來", "誠品"]);
  });

  it("只隱藏那個小類底下的品項", async () => {
    const lunch = accounts.category("午餐").id;
    const dinner = accounts.category("晚餐").id;
    await record(
      expense({ categoryId: lunch, item: "八方雲集", date: daysAgo(1) }),
      expense({ categoryId: dinner, item: "八方雲集", date: daysAgo(1) }),
    );

    await putJson("/item-preferences", { categoryId: lunch, item: "八方雲集", hidden: true });

    expect(await quickItems(lunch)).toEqual([]);
    expect(await quickItems(dinner)).toEqual(["八方雲集"]);
  });

  it("可以先隱藏還沒用過的品項，品項前後的空白會去掉", async () => {
    const id = accounts.category("課程").id;

    const res = await putJson("/item-preferences", { categoryId: id, item: "  Hahow ", hidden: true });

    expect(await res.json()).toEqual({ categoryId: id, item: "Hahow", hidden: true });
    const row = await env.DB.prepare("SELECT hidden FROM item_preferences WHERE category_id = ? AND item = ?")
      .bind(id, "Hahow")
      .first();
    expect(row).toEqual({ hidden: 1 });
  });

  it.each([
    ["品項是空白", (id: number) => ({ categoryId: id, item: "  ", hidden: true })],
    ["hidden 不是布林", (id: number) => ({ categoryId: id, item: "誠品", hidden: "yes" })],
    ["小類不存在", () => ({ categoryId: 999999, item: "誠品", hidden: true })],
  ])("%s時回 400", async (_label, body) => {
    const res = await putJson("/item-preferences", body(accounts.category("書籍").id));

    expect(res.status).toBe(400);
  });
});

describe("選了品項後的預設值", () => {
  it("每個品項附上次的金額、付款帳戶和付款方式", async () => {
    const id = accounts.category("火車").id;
    const post = accounts.paymentAccount("郵局");
    const esun = accounts.paymentAccount("玉山綜存");
    await record(
      expense({ categoryId: id, item: "台鐵", amount: 87, paymentAccountId: post.id, paymentMethod: "card", date: daysAgo(5) }),
      // 補記比較早的交易日，仍然是最後一次使用。
      expense({ categoryId: id, item: "台鐵", amount: 120, paymentAccountId: esun.id, paymentMethod: "transfer", date: daysAgo(30) }),
    );

    const [suggestion] = (await suggestionsOf(id)).quick;

    expect(suggestion).toEqual({
      item: "台鐵",
      lastAmount: 120,
      payment: { accountId: esun.id, method: "transfer" },
      hidden: false,
    });
  });

  it("回傳全域上次使用的付款帳戶和付款方式", async () => {
    const esun = accounts.paymentAccount("玉山綜存");
    await record(
      expense({ categoryId: accounts.category("計程車").id, item: "Uber", paymentAccountId: esun.id, paymentMethod: "card" }),
    );

    expect((await suggestionsOf(accounts.category("大眾運輸").id)).lastPayment).toEqual({ accountId: esun.id, method: "card" });
  });

  it("品項上次用的付款帳戶已封存時，改用全域上次用的值", async () => {
    const id = accounts.category("日用品").id;
    const settle = accounts.paymentAccount("玉山交割");
    const post = accounts.paymentAccount("郵局");
    await record(
      expense({ categoryId: id, item: "寶雅", paymentAccountId: settle.id, paymentMethod: "transfer", date: daysAgo(1) }),
      expense({ categoryId: accounts.category("3C").id, item: "燦坤", paymentAccountId: post.id, paymentMethod: "card" }),
    );
    await env.DB.prepare("UPDATE accounts SET archived_at = ? WHERE id = ?").bind(new Date().toISOString(), settle.id).run();

    const [suggestion] = (await suggestionsOf(id)).quick;

    expect(suggestion.payment).toEqual({ accountId: post.id, method: "card" });
  });

  it("收入的品項只帶存入帳戶，沒有付款方式", async () => {
    const id = accounts.incomeCategory("家人給").id;
    const post = accounts.paymentAccount("郵局");
    await record(income({ categoryId: id, item: "紅包", paymentAccountId: post.id, date: daysAgo(1) }));

    const body = await suggestionsOf(id);

    expect(body.quick[0].payment).toEqual({ accountId: post.id, method: null });
    expect(body.lastPayment.method).toBeNull();
  });
});
