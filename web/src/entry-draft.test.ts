import { describe, expect, it } from "vitest";
import type { Bootstrap, TransferTransaction } from "./api";
import { type Draft, type DraftAction, reduceDraft, startEditing, startNew, submissionOf, viewOf } from "./entry-draft";
import { expenseTransaction } from "./test-fixtures";
import { type FxEntry, revalue } from "../../worker/src/fx-cost";

// 記帳草稿：從起點（網址或編輯中的交易）開始，經過動作，檢查畫面的決策、能不能存、要送出的交易和預覽。

const accounts = [
  { id: 1, name: "現金", icon: null, currency: "TWD", isCash: true },
  { id: 2, name: "郵局", icon: null, currency: "TWD", isCash: false },
  { id: 4, name: "日圓活存", icon: null, currency: "JPY", isCash: false },
  { id: 6, name: "現金（JPY）", icon: null, currency: "JPY", isCash: true },
  { id: 8, name: "美元活存", icon: null, currency: "USD", isCash: false },
];
const lunch = { id: 11, name: "午餐", icon: "restaurant", color: "#c96", isSystem: false, uses: 5 };
const dinner = { id: 12, name: "晚餐", icon: null, color: null, isSystem: false, uses: 9 };
const salary = { id: 21, name: "薪水", icon: null, color: null, isSystem: false, uses: 1 };
const bootstrap: Bootstrap = {
  expenseGroups: [
    { id: 10, name: "餐飲", icon: null, color: null, categories: [lunch, dinner, { ...lunch, id: 13, name: "未記錄的現金支出", isSystem: true }] },
  ],
  incomeGroups: [{ id: 20, name: "收入", icon: null, color: null, categories: [salary] }],
  paymentAccounts: accounts,
  paymentDefaults: { expense: { accountId: 2, method: "card" }, income: { accountId: 2 } },
  tags: [{ id: 7, name: "旅行" }],
};

const DAY = "2026-10-20";
const NOW = "2026-10-20T04:00:00.000Z";
const meta = { id: "new-id", source: "mobile" as const, now: NOW };

/** 依序套用動作；"123" 這種字串是依序按計算機鍵。 */
function act(draft: Draft, ...actions: (DraftAction | string)[]): Draft {
  return actions.reduce<Draft>((d, a) => {
    if (typeof a !== "string") return reduceDraft(d, a);
    return [...a].reduce((dd, key) => reduceDraft(dd, { type: "key", key: key as never }), d);
  }, draft);
}

const fresh = (search = "") => startNew(bootstrap, search, DAY);
const pay = (accountId: number): DraftAction => ({ type: "account", accountId });
const jpy: DraftAction = { type: "currency", currency: "JPY" };
const rate = (r: number | null, currency: "JPY" | "USD" = "JPY"): DraftAction => ({ type: "fxRate", currency, date: DAY, rate: r });
const cost = (accountId: number, c: { balance: number; rate: number | null; cost: number } | null): DraftAction =>
  ({ type: "fxCost", accountId, date: DAY, cost: c });
const toSide: DraftAction = { type: "side", side: "to" };
const transfer = (fromAccountId: number, toAccountId: number): DraftAction[] =>
  [{ type: "kind", kind: "transfer" }, { type: "transfer", transfer: { fromAccountId, toAccountId } }];
const created = (draft: Draft) => {
  const change = submissionOf(draft, meta);
  if (change?.type !== "create") throw new Error("沒有要新增的交易");
  return change;
};

describe("台幣支出", () => {
  it("預設最常用的小類和上次的付款帳戶，按金額就能存，送出台幣的新增和預覽", () => {
    const draft = act(fresh(), "120");
    const view = viewOf(draft);

    expect(view.category?.name).toBe("晚餐");
    expect(view.categories.map((c) => c.name)).toEqual(["晚餐", "午餐"]);
    expect(view.paymentLabel).toBe("郵局・刷卡");
    expect(view.currency).toBe("TWD");
    expect(view.amounts).toMatchObject({ type: "one", value: "120", caption: "", estimate: "", problem: null, foreign: false });
    expect(view.fxRateRequest).toBeNull();
    expect(view.fxCostRequest).toBeNull();
    expect(view.canSave).toBe(true);

    expect(submissionOf(draft, meta)).toEqual({
      type: "create",
      id: "new-id",
      body: {
        id: "new-id",
        kind: "expense",
        date: DAY,
        item: "晚餐",
        note: null,
        amount: 120,
        tagIds: [],
        source: "mobile",
        categoryId: 12,
        paymentAccountId: 2,
        paymentMethod: "card",
        currency: "TWD",
        homeAmount: null,
      },
      preview: {
        id: "new-id",
        kind: "expense",
        date: DAY,
        item: "晚餐",
        note: null,
        amount: 120,
        isEstimate: false,
        foreign: null,
        category: { id: 12, name: "晚餐", icon: null, color: null },
        paymentAccount: { id: 2, name: "郵局" },
        paymentMethod: "card",
        homeAmount: null,
        tags: [],
        status: "pending",
        source: "mobile",
        version: 0,
        createdAt: NOW,
        updatedAt: NOW,
      },
    });
  });

  it("還沒輸入金額時不能存，也沒有要送出的交易", () => {
    expect(viewOf(fresh()).canSave).toBe(false);
    expect(submissionOf(fresh(), meta)).toBeNull();
  });

  it("算式還沒打完時先顯示前面那段的結果，算式寫在小字；送出算出的金額", () => {
    const draft = act(fresh(), "87+");
    expect(viewOf(draft).amounts).toMatchObject({ value: "87", caption: "87+" });
    expect(created(act(draft, "13")).body).toMatchObject({ amount: 100 });
  });

  it("品項、備註、標籤和交易日帶進送出的交易；新增的標籤馬上選起來", () => {
    const draft = act(
      fresh(),
      "60",
      { type: "item", item: " 便當 " },
      { type: "note", note: " 和朋友 " },
      // 連按兩次前一天。
      { type: "shiftDate", days: -1 },
      { type: "shiftDate", days: -1 },
      { type: "tagCreated", tag: { id: 9, name: "非必要" } },
    );

    expect(viewOf(draft).tagNames).toBe("#非必要");
    const { body, preview } = created(draft);
    expect(body).toMatchObject({ item: "便當", note: "和朋友", date: "2026-10-18", tagIds: [9] });
    expect(preview).toMatchObject({ tags: [{ id: 9, name: "非必要" }] });
  });

  it("新增的小類放進它的大類並選起來", () => {
    const category = { id: 14, name: "宵夜", icon: null, color: null, groupId: 10, isSystem: false, archived: false, uses: 0 };
    const draft = act(fresh(), { type: "categoryCreated", category });

    expect(viewOf(draft)).toMatchObject({ category: { name: "宵夜" } });
    expect(viewOf(draft).categories.map((c) => c.name)).toEqual(["晚餐", "午餐", "宵夜"]);
  });

  it("換到現金帳戶時付款方式變成現金，幣別只能記台幣", () => {
    const view = viewOf(act(fresh(), jpy, pay(1)));
    expect(view).toMatchObject({
      paymentLabel: "現金",
      currency: "TWD",
      currencyFixed: false,
      lock: { currency: "TWD", reason: "付款帳戶是現金，只能記台幣" },
      fxRateRequest: null,
    });
  });
});

describe("台幣銀行帳戶刷卡付 JPY", () => {
  it("依交易日匯率估算台幣金額：匯率讀到前寫「…」，讀到後換算，預覽是估算", () => {
    const draft = act(fresh(), jpy, "180");

    expect(viewOf(draft)).toMatchObject({
      currency: "JPY",
      currencyFixed: false,
      lock: null,
      epayFromHome: false,
      fxRateRequest: { currency: "JPY", date: DAY },
      fxCostRequest: null,
      amounts: { type: "one", value: "180", estimate: "≈ NT$…・估算", foreign: true },
      canSave: true,
    });

    const priced = act(draft, rate(0.2134));
    expect(viewOf(priced).amounts).toMatchObject({ estimate: "≈ NT$38・估算" });
    const { body, preview } = created(priced);
    expect(body).toMatchObject({ amount: 180, currency: "JPY", paymentMethod: "card", homeAmount: null });
    expect(preview).toMatchObject({ amount: 38, isEstimate: true, foreign: { currency: "JPY", amount: 180, rate: 0.2134 } });
  });

  it("點常用品項：帶入上次的付款方式，但外幣不帶入上次的台幣金額", () => {
    const suggestion = { item: "拉麵", lastAmount: 250, payment: { accountId: 2, method: "transfer" as const }, hidden: false };

    const foreign = act(fresh(), jpy, { type: "pickItem", suggestion });
    expect(viewOf(foreign)).toMatchObject({ paymentLabel: "郵局・轉帳", amounts: { value: "0", caption: "" }, canSave: false });

    const home = act(fresh(), { type: "pickItem", suggestion });
    expect(viewOf(home)).toMatchObject({ amounts: { value: "250", caption: "上次金額", empty: true }, canSave: true });
    expect(created(home).body).toMatchObject({ item: "拉麵", amount: 250, paymentMethod: "transfer" });
    // 換成外幣、換小類或自己改品項時，上次金額就不算數。
    expect(viewOf(act(home, jpy)).canSave).toBe(false);
    expect(viewOf(act(home, { type: "category", categoryId: 11 })).canSave).toBe(false);
    expect(viewOf(act(home, { type: "item", item: "拉麵飯" })).canSave).toBe(false);
  });
});

describe("從 JPY 帳戶付款", () => {
  const fromJpy = () => act(fresh(), pay(4), "1000", rate(0.2134));

  it("幣別固定成帳戶的幣別，要抓這個帳戶在交易日之前的換匯成本", () => {
    expect(viewOf(fromJpy())).toMatchObject({
      currency: "JPY",
      currencyFixed: true,
      lock: { currency: "JPY", reason: "付款帳戶是日圓活存，幣別固定為 JPY", fixed: true },
      fxCostRequest: { accountId: 4, date: DAY },
      amounts: { estimate: "≈ NT$…・換匯成本" },
    });
  });

  it("原幣餘額夠：依換匯成本換算，不是估算", () => {
    const draft = act(fromJpy(), cost(4, { balance: 5000, rate: 0.21, cost: 1050 }));

    expect(viewOf(draft).amounts).toMatchObject({ estimate: "≈ NT$210・換匯成本" });
    expect(created(draft).preview).toMatchObject({ amount: 210, isEstimate: false, foreign: { amount: 1000, rate: 0.21 } });
  });

  it("原幣餘額不夠：改用市場匯率估算", () => {
    const draft = act(fromJpy(), cost(4, { balance: 500, rate: 0.21, cost: 105 }));

    expect(viewOf(draft).amounts).toMatchObject({ estimate: "≈ NT$213・估算" });
    expect(created(draft).preview).toMatchObject({ amount: 213, isEstimate: true, foreign: { rate: 0.2134 } });
  });

  it("原幣餘額剛好用完：預覽的台幣金額和存檔後伺服器重算的一樣", () => {
    // 換 3 次日圓、付 2 次，最後一筆把剩下的日圓剛好用完：不乘匯率，直接扣掉剩下的台幣成本。
    const entry = (txId: string, date: string, orig: number, fixed: number | null): FxEntry => ({
      txId, date, createdAt: `${date}T00:00:00Z`, opening: false, orig, fixed,
    });
    const entries = [
      entry("a", "2026-10-01", 33333, 10000),
      entry("b", "2026-10-02", -12345.67, null),
      entry("c", "2026-10-03", 777.77, 233),
      entry("d", "2026-10-04", -9999.99, null),
      entry("last", DAY, -11765.11, null),
    ];
    const { values, before } = revalue(entries, () => 0.2134);

    const draft = act(fresh(), pay(4), "11765.11", rate(0.2134), cost(4, before.get("last")!));
    expect(created(draft).preview).toMatchObject({ amount: -values.get("last")!.amount, isEstimate: false });
  });

  it("別的帳戶的換匯成本不算數", () => {
    const draft = act(fromJpy(), cost(6, { balance: 5000, rate: 0.21, cost: 1050 }));
    expect(viewOf(draft).amounts).toMatchObject({ estimate: "≈ NT$…・換匯成本" });
  });
});

describe("電子支付付 JPY", () => {
  const epay = () => act(fresh(), { type: "method", method: "epay" }, jpy);

  it("照實記：原幣和台幣兩個金額框，兩個都填了才能存，不抓換匯成本", () => {
    const draft = act(epay(), "1000");
    const view = viewOf(draft);

    expect(view).toMatchObject({ paidAtHome: true, epayFromHome: true, fxCostRequest: null, canSave: false });
    expect(view.amounts).toMatchObject({
      type: "two",
      small: false,
      boxes: [
        { label: "原幣", currency: "JPY", value: "1,000", active: true },
        { label: "台幣", currency: "TWD", value: "0", empty: true, active: false },
      ],
    });

    const paid = act(draft, toSide, "220");
    expect(viewOf(paid)).toMatchObject({ canSave: true, amounts: { boxes: [{ active: false }, { value: "220", active: true }] } });
    const { body, preview } = created(act(paid, rate(0.2134)));
    expect(body).toMatchObject({ amount: 1000, currency: "JPY", paymentMethod: "epay", homeAmount: 220 });
    expect(preview).toMatchObject({ amount: 220, isEstimate: false, homeAmount: 220, foreign: { amount: 1000, rate: 0.22 } });
  });

  it("任一邊的金額太長時，兩個框一起縮小", () => {
    expect(viewOf(act(epay(), "12345.5")).amounts).toMatchObject({ type: "two", small: true });
  });

  it("電子支付付台幣只有一個金額框", () => {
    const view = viewOf(act(fresh(), { type: "method", method: "epay" }, "120"));
    expect(view).toMatchObject({ paidAtHome: false, epayFromHome: true, amounts: { type: "one" } });
  });
});

describe("外幣收入", () => {
  it("存進台幣銀行帳戶：沒有付款方式，依匯率估算", () => {
    const draft = act(fresh("?kind=income"), { type: "currency", currency: "USD" }, "100", rate(32.1, "USD"));

    expect(viewOf(draft)).toMatchObject({
      category: { name: "薪水" },
      paymentLabel: "存入 郵局",
      fxRateRequest: { currency: "USD", date: DAY },
      amounts: { estimate: "≈ NT$3,210・估算" },
    });
    const { body, preview } = created(draft);
    expect(body).toMatchObject({ kind: "income", paymentMethod: null, currency: "USD", amount: 100 });
    expect(preview).toMatchObject({ amount: 3210, isEstimate: true, paymentMethod: null });
  });

  it("存進外幣帳戶：錢流入，有換匯成本就用，原幣餘額不夠也一樣", () => {
    const draft = act(fresh("?kind=income"), pay(4), "1000", rate(0.2134), cost(4, { balance: 10, rate: 0.2, cost: 2 }));

    expect(viewOf(draft).amounts).toMatchObject({ estimate: "≈ NT$200・換匯成本" });
    expect(created(draft).preview).toMatchObject({ amount: 200, isEstimate: false });
  });
});

describe("台幣換外幣", () => {
  it("付出和換到兩個金額框，寫出換算的匯率；不抓匯率和換匯成本", () => {
    const draft = act(fresh(), ...transfer(2, 4), "3000", toSide, "13000");
    const view = viewOf(draft);

    expect(view).toMatchObject({
      paymentLabel: null,
      categories: [],
      fxRateRequest: null,
      fxCostRequest: null,
      rateCaption: "1 JPY = 0.2308 TWD",
      canSave: true,
      amounts: { type: "two", boxes: [{ label: "付出", currency: "TWD", value: "3,000" }, { label: "換到", currency: "JPY", value: "13,000" }] },
    });
    const { body, preview } = created(draft);
    expect(body).toEqual({
      id: "new-id", kind: "transfer", date: DAY, item: "", note: null, amount: 3000, tagIds: [], source: "mobile",
      fromAccountId: 2, toAccountId: 4, toAmount: 13000,
    });
    expect(preview).toMatchObject({
      amount: 3000,
      fromAccount: { id: 2, name: "郵局" },
      toAccount: { id: 4, name: "日圓活存" },
      exchange: { from: { currency: "TWD", amount: 3000 }, to: { currency: "JPY", amount: 13000 } },
      foreign: null,
    });
  });

  it("還沒填換到的金額時不能存", () => {
    const draft = act(fresh(), ...transfer(2, 4), "3000");
    expect(viewOf(draft)).toMatchObject({ canSave: false, rateCaption: "輸入付出和換到的金額，算出匯率" });
  });
});

describe("台幣帳戶之間的轉帳", () => {
  it("一個台幣金額框，沒有小類和付款方式", () => {
    const draft = act(fresh(), ...transfer(2, 1), "3000");

    expect(viewOf(draft)).toMatchObject({ currency: "TWD", amounts: { type: "one", caption: "", estimate: "" }, canSave: true });
    expect(created(draft).preview).toMatchObject({ amount: 3000, exchange: null, foreign: null, fxGainLoss: null });
  });
});

const { category: _c, paymentAccount: _p, paymentMethod: _m, homeAmount: _h, isEstimate: _e, ...txBase } = expenseTransaction();
const exchangeBack: TransferTransaction = {
  ...txBase,
  id: "x1",
  kind: "transfer",
  date: DAY,
  item: "換回台幣",
  version: 2,
  amount: 2700,
  fromAccount: { id: 4, name: "日圓活存" },
  toAccount: { id: 2, name: "郵局" },
  exchange: { from: { currency: "JPY", amount: 10000 }, to: { currency: "TWD", amount: 2700 }, rate: 0.27 },
  foreign: null,
  fxGainLoss: { amount: 50, category: { id: 90, name: "匯兌損益", icon: null, color: null } },
};

describe("外幣換回台幣", () => {
  it("編輯時寫出存下來的匯兌損益；金額沒改時預覽沿用它", () => {
    const draft = startEditing(exchangeBack, bootstrap);

    expect(viewOf(draft)).toMatchObject({ rateCaption: "1 JPY = 0.27 TWD・匯兌損益 −50", canSave: true });
    expect(submissionOf(draft, meta)).toMatchObject({
      type: "update",
      id: "x1",
      patch: { kind: "transfer", item: "換回台幣", amount: 10000, toAmount: 2700, fromAccountId: 4, toAccountId: 2, version: 2 },
      preview: { version: 3, fxGainLoss: { amount: 50 } },
    });
  });

  it("金額改了就不寫匯兌損益，預覽先當作沒有", () => {
    const draft = act(startEditing(exchangeBack, bootstrap), { type: "key", key: "AC" }, "9000");

    expect(viewOf(draft).rateCaption).toBe("1 JPY = 0.3 TWD");
    expect(submissionOf(draft, meta)?.preview).toMatchObject({ fxGainLoss: null });
  });
});

describe("同幣別外幣帳戶之間的轉帳", () => {
  it("一個原幣金額框，讀轉出帳戶的換匯成本換算台幣", () => {
    const draft = act(fresh(), ...transfer(4, 6), "30000", rate(0.2134));

    expect(viewOf(draft)).toMatchObject({
      currency: "JPY",
      currencyFixed: true,
      fxCostRequest: { accountId: 4, date: DAY },
      amounts: { type: "one", caption: "JPY", estimate: "≈ NT$…・換匯成本" },
    });

    const priced = act(draft, cost(4, { balance: 50000, rate: 0.29, cost: 14500 }));
    expect(viewOf(priced).amounts).toMatchObject({ estimate: "≈ NT$8,700・換匯成本" });
    const { body, preview } = created(priced);
    expect(body).toMatchObject({ amount: 30000, toAmount: null, fromAccountId: 4, toAccountId: 6 });
    expect(preview).toMatchObject({ amount: 8700, exchange: null, foreign: { currency: "JPY", amount: 30000, rate: 0.29 } });
  });
});

describe("不能轉帳的組合", () => {
  it.each([
    ["不同外幣之間", 4, 8, "不同外幣之間不能直接兌換，請經過台幣帳戶"],
    ["同一個帳戶", 2, 2, "轉出和轉入不能是同一個帳戶"],
  ])("%s：金額區只寫原因，不能存，也不抓匯率和換匯成本", (_name, from, to, message) => {
    const draft = act(fresh(), ...transfer(from, to), "100");

    expect(viewOf(draft)).toMatchObject({
      amounts: { type: "blocked", message },
      canSave: false,
      rateCaption: null,
      fxRateRequest: null,
      fxCostRequest: null,
    });
    expect(submissionOf(draft, meta)).toBeNull();
  });
});

describe("編輯記在封存帳戶和小類上的舊交易", () => {
  const old = expenseTransaction({
    id: "old",
    date: DAY,
    item: "早餐",
    note: "和朋友",
    tags: [{ id: 7, name: "旅行" }],
    category: { id: 30, name: "早餐", icon: null, color: null },
    paymentAccount: { id: 99, name: "舊信用卡" },
    paymentMethod: "card",
    version: 4,
  });

  it("封存的小類排在最後也選得到；帳戶已封存時改用預設帳戶，品項是小類名時留空", () => {
    const draft = startEditing(old, bootstrap);
    const view = viewOf(draft);

    expect(view.categories.map((c) => c.name)).toEqual(["晚餐", "午餐", "早餐"]);
    expect(view).toMatchObject({ category: { id: 30 }, paymentLabel: "郵局・刷卡", tagNames: "#旅行", canSave: true });
    expect(draft.item).toBe("");
    expect(submissionOf(draft, meta)).toMatchObject({
      type: "update",
      id: "old",
      patch: { categoryId: 30, item: "早餐", note: "和朋友", tagIds: [7], amount: 120, paymentAccountId: 2, version: 4 },
      preview: { id: "old", version: 5, category: { id: 30, name: "早餐" } },
    });
  });

  it("切到別的分頁再切回來，封存的小類還在清單裡", () => {
    const draft = act(startEditing(old, bootstrap), { type: "kind", kind: "income" }, { type: "kind", kind: "expense" });
    expect(viewOf(draft).categories.map((c) => c.name)).toContain("早餐");
  });

  it("編輯時換匯成本不算進編輯中的這一筆", () => {
    const tx = expenseTransaction({ id: "j", date: DAY, paymentAccount: { id: 4, name: "日圓活存" }, foreign: { currency: "JPY", amount: 1000, rate: 0.21 } });
    expect(viewOf(startEditing(tx, bootstrap)).fxCostRequest).toEqual({ accountId: 4, date: DAY, txId: "j" });
  });
});

describe("切換分頁", () => {
  it("第二個金額框和輸入中的那一邊屬於原本的分頁，切換後重設", () => {
    const paid = act(fresh(), { type: "method", method: "epay" }, jpy, "1000", toSide, "220");
    expect(viewOf(paid).amounts).toMatchObject({ boxes: [{}, { value: "220" }] });

    const back = act(paid, { type: "kind", kind: "income" }, { type: "kind", kind: "expense" }, { type: "method", method: "epay" });
    expect(viewOf(back)).toMatchObject({ canSave: false, amounts: { boxes: [{ active: true }, { active: false, empty: true }] } });
    // 計算機又輸入第一個金額框；台幣重新輸入後送出的是新的台幣金額，不是原本的 220。
    expect(viewOf(act(back, "5")).amounts).toMatchObject({ boxes: [{ value: "10,005" }, { value: "0" }] });
    expect(submissionOf(back, meta)).toBeNull();
    const { body, preview } = created(act(back, toSide, "2200"));
    expect(body).toMatchObject({ amount: 1000, homeAmount: 2200 });
    expect(preview).toMatchObject({ amount: 2200, homeAmount: 2200 });
  });

  it("電子支付付外幣切到收入：收入沒有第二個金額框，送出的交易不帶台幣金額", () => {
    const paid = act(fresh(), { type: "method", method: "epay" }, jpy, "1000", toSide, "220");
    const income = act(paid, { type: "kind", kind: "income" }, { type: "currency", currency: "JPY" }, rate(0.2134));

    expect(viewOf(income)).toMatchObject({ paidAtHome: false, amounts: { type: "one", value: "1,000" }, canSave: true });
    const { body, preview } = created(income);
    expect(body).toMatchObject({ kind: "income", amount: 1000, homeAmount: null, paymentMethod: null });
    expect(preview).toMatchObject({ amount: 213, isEstimate: true, homeAmount: null });
  });

  it("兌換切到支出後，第二個金額框清掉，品項清掉、小類換成最常用的；轉帳的帳戶切回來還在", () => {
    const exchanged = act(fresh(), ...transfer(2, 4), "3000", toSide, "13000");
    const expense = act(exchanged, { type: "kind", kind: "expense" });

    expect(viewOf(expense)).toMatchObject({ category: { name: "晚餐" }, amounts: { type: "one", value: "3,000" } });
    const back = viewOf(act(expense, { type: "kind", kind: "transfer" }));
    expect(back.amounts).toMatchObject({
      type: "two",
      boxes: [{ currency: "TWD", value: "3,000", active: true }, { currency: "JPY", value: "0", active: false }],
    });
  });
});

describe("從 Apple Pay 捷徑的網址進來", () => {
  it("帶入金額、品項、帳戶和付款方式，直接按 OK 就能存", () => {
    const draft = fresh("?amount=177&item=%20麥當勞%20&account=現金&kind=expense&method=card");

    expect(viewOf(draft)).toMatchObject({ paymentLabel: "現金", amounts: { value: "177" }, canSave: true });
    const { body, preview } = created(draft);
    expect(body).toMatchObject({ item: "麥當勞", amount: 177, paymentAccountId: 1, paymentMethod: "cash", currency: "TWD" });
    expect(preview).toMatchObject({ item: "麥當勞", amount: 177, paymentAccount: { id: 1, name: "現金" }, paymentMethod: "cash" });
  });

  it("account 可以是 id；方式合帳戶的規則時沿用", () => {
    expect(viewOf(fresh("?account=2&method=epay")).paymentLabel).toBe("郵局・電子支付");
  });

  it.each([
    ["帳戶不存在", "?account=台新&amount=50", "50"],
    ["金額不是數字", "?amount=abc", "0"],
    ["金額是負的", "?amount=-5", "0"],
    ["金額超過計算機的位數", "?amount=1234567890", "0"],
    ["method 不支援", "?method=atm&amount=0177", "177"],
  ])("%s時只忽略那個參數", (_name, search, value) => {
    expect(viewOf(fresh(search))).toMatchObject({ paymentLabel: "郵局・刷卡", amounts: { value } });
  });

  it("kind=income 時是收入，用收入的預設帳戶", () => {
    expect(viewOf(fresh("?kind=income&amount=30000"))).toMatchObject({ paymentLabel: "存入 郵局", category: { name: "薪水" } });
  });
});

describe("匯率和換匯成本讀不到", () => {
  it("匯率還在讀時預覽先沒有台幣金額；讀不到時說明存檔後補上，照樣能存", () => {
    const draft = act(fresh(), jpy, "180");
    expect(created(draft).preview).toMatchObject({ amount: null, foreign: { rate: null } });

    const failed = act(draft, { type: "fxRateFailed", currency: "JPY", date: DAY });
    expect(viewOf(failed)).toMatchObject({ amounts: { estimate: "估算金額存檔後補上" }, canSave: true });
    expect(created(failed).preview).toMatchObject({ amount: null, isEstimate: true, foreign: { rate: null } });
  });

  it("編輯時讀不到匯率，保留交易存的匯率", () => {
    const tx = expenseTransaction({ date: DAY, amount: 38, isEstimate: true, foreign: { currency: "JPY", amount: 180, rate: 0.2134 } });
    const draft = act(startEditing(tx, bootstrap), { type: "fxRateFailed", currency: "JPY", date: DAY });

    expect(viewOf(draft).amounts).toMatchObject({ estimate: "≈ NT$38・估算" });
  });

  it("換交易日後要抓那天的匯率，舊的匯率不算數", () => {
    const draft = act(fresh(), jpy, "180", rate(0.2134), { type: "date", date: "2026-10-21" });

    expect(viewOf(draft)).toMatchObject({ fxRateRequest: { currency: "JPY", date: "2026-10-21" }, amounts: { estimate: "≈ NT$…・估算" } });
  });

  it("離線時抓不到換匯成本：說明存檔後算出，照樣能存，預覽先沒有台幣金額", () => {
    const draft = act(fresh(), pay(4), "1000", { type: "fxRateFailed", currency: "JPY", date: DAY }, cost(4, null));

    expect(viewOf(draft)).toMatchObject({ amounts: { estimate: "台幣金額存檔後算出" }, canSave: true });
    expect(created(draft).preview).toMatchObject({ amount: null, isEstimate: false });
  });
});
