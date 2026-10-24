import { SELF } from "cloudflare:test";
import { describe, expect, it } from "vitest";

describe("GET /api/bootstrap", () => {
  it("回傳九個支出大類、四個收入大類、底下的小類和付款帳戶", async () => {
    const res = await SELF.fetch("https://ledger.test/api/bootstrap");
    expect(res.status).toBe(200);
    const body: any = await res.json();

    expect(body.expenseGroups.map((g: any) => g.name)).toEqual([
      "飲食", "消費", "娛樂", "交通", "生活", "學習", "健康", "數位", "其他",
    ]);
    const entertainment = body.expenseGroups.find((g: any) => g.name === "娛樂");
    expect(entertainment.categories.map((c: any) => c.name)).toEqual(
      expect.arrayContaining(["周邊", "CD/碟片", "遊戲儲值", "訂閱", "門票"]),
    );
    const other = body.expenseGroups.find((g: any) => g.name === "其他");
    expect(other.categories.map((c: any) => c.name)).toContain("未記錄的現金支出");

    // 收入大類是 #30 加的；原本的收入小類搬到對應的大類。
    const income = Object.fromEntries(body.incomeGroups.map((g: any) => [g.name, g.categories.map((c: any) => c.name)]));
    expect(income).toEqual({ 薪水: ["薪資"], 買賣: [], 投資: ["股利"], 其他: ["獎學金", "家人給", "其他"] });
    expect(body.paymentAccounts.map((a: any) => a.name)).toEqual([
      "現金", "郵局", "玉山綜存", "玉山交割",
    ]);
  });
});

describe("系統小類", () => {
  it("「未記錄的現金支出」標記為系統小類，一般小類不是", async () => {
    const body: any = await (await SELF.fetch("https://ledger.test/api/bootstrap")).json();
    const categories = body.expenseGroups.flatMap((g: any) => g.categories);

    expect(categories.find((c: any) => c.name === "未記錄的現金支出").isSystem).toBe(true);
    expect(categories.find((c: any) => c.name === "午餐").isSystem).toBe(false);
  });
});
