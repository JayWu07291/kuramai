import { describe, expect, it } from "vitest";
import type { Bootstrap, Transaction } from "./api";
import {
  categoryChoices, choosePayment, defaultCategory, defaultTransfer, editEntry, entersHomeAmount, exchangeCurrencies, initialEntry,
  paymentLabel, suggestedPayment, transferCurrency, transferProblem,
} from "./entry-params";
import { expenseTransaction } from "./test-fixtures";

const accounts = [
  { id: 1, name: "現金", icon: null, currency: "TWD", isCash: true },
  { id: 2, name: "郵局", icon: null, currency: "TWD", isCash: false },
  { id: 3, name: "玉山綜存", icon: null, currency: "TWD", isCash: false },
];

const bootstrap: Bootstrap = {
  expenseGroups: [],
  incomeGroups: [],
  paymentAccounts: accounts,
  paymentDefaults: { expense: { accountId: 3, method: "transfer" }, income: { accountId: 2 } },
  tags: [],
};

describe("initialEntry", () => {
  it("沒有網址參數時，用全域上次使用的付款帳戶和付款方式", () => {
    expect(initialEntry("", bootstrap)).toEqual({
      kind: "expense",
      expr: "",
      item: "",
      payment: { accountId: 3, method: "transfer" },
      categoryId: null,
    });
  });

  it("帶入 amount、item、account、kind", () => {
    expect(initialEntry("?amount=177&item=麥當勞&account=郵局&kind=expense", bootstrap)).toEqual({
      kind: "expense",
      expr: "177",
      item: "麥當勞",
      payment: { accountId: 2, method: "card" },
      categoryId: null,
    });
  });

  it("account 也可以是付款帳戶的 id", () => {
    expect(initialEntry("?account=1", bootstrap).payment).toEqual({ accountId: 1, method: "cash" });
  });

  it("method 合帳戶的規則時沿用", () => {
    expect(initialEntry("?account=郵局&method=transfer", bootstrap).payment).toEqual({ accountId: 2, method: "transfer" });
    expect(initialEntry("?account=郵局&method=epay", bootstrap).payment).toEqual({ accountId: 2, method: "epay" });
  });

  it("帳戶和付款方式的組合不合規則時，付款方式改用帳戶允許的第一個", () => {
    expect(initialEntry("?account=現金&method=card", bootstrap).payment).toEqual({ accountId: 1, method: "cash" });
    expect(initialEntry("?account=郵局&method=cash", bootstrap).payment).toEqual({ accountId: 2, method: "card" });
    expect(initialEntry("?account=現金&method=epay", bootstrap).payment).toEqual({ accountId: 1, method: "cash" });
  });

  it("kind=income 時用收入的預設帳戶", () => {
    expect(initialEntry("?kind=income", bootstrap)).toMatchObject({ kind: "income", payment: { accountId: 2 } });
  });

  it.each([
    ["帳戶不存在", "?account=台新&amount=50", { payment: { accountId: 3, method: "transfer" }, expr: "50" }],
    ["金額不是數字", "?amount=abc&item=麥當勞", { expr: "", item: "麥當勞" }],
    ["金額是 0", "?amount=0", { expr: "" }],
    ["金額是負的", "?amount=-5", { expr: "" }],
    ["金額超過計算機的位數", "?amount=1234567890", { expr: "" }],
    ["kind 不支援", "?kind=gift", { kind: "expense" }],
    ["method 不支援", "?method=atm", { payment: { accountId: 3, method: "transfer" } }],
  ])("%s時忽略該參數，其他參數照常帶入", (_label, search, expected) => {
    expect(initialEntry(search, bootstrap)).toMatchObject(expected);
  });

  it("金額去掉開頭多餘的 0，小數照留", () => {
    expect(initialEntry("?amount=0177", bootstrap).expr).toBe("177");
    expect(initialEntry("?amount=12.5", bootstrap).expr).toBe("12.5");
  });

  it("品項去掉前後空白", () => {
    expect(initialEntry("?item=%20麥當勞%20", bootstrap).item).toBe("麥當勞");
  });

  it("預設帳戶不在列表裡時，用第一個付款帳戶", () => {
    const stale = { ...bootstrap, paymentDefaults: { expense: { accountId: 99, method: "card" as const }, income: { accountId: 99 } } };
    expect(initialEntry("", stale).payment).toEqual({ accountId: 1, method: "cash" });
  });
});

describe("choosePayment", () => {
  it("選現金帳戶時，付款方式自動變成現金", () => {
    expect(choosePayment(accounts, { accountId: 3, method: "card" }, 1)).toEqual({ accountId: 1, method: "cash" });
  });

  it("選銀行帳戶時，原本是現金就改成刷卡，原本是轉帳就保留", () => {
    expect(choosePayment(accounts, { accountId: 1, method: "cash" }, 2)).toEqual({ accountId: 2, method: "card" });
    expect(choosePayment(accounts, { accountId: 3, method: "transfer" }, 2)).toEqual({ accountId: 2, method: "transfer" });
  });
});

describe("paymentLabel", () => {
  it("銀行帳戶顯示帳戶和付款方式，現金帳戶只顯示帳戶名稱，收入顯示存入哪個帳戶", () => {
    expect(paymentLabel(accounts, "expense", { accountId: 3, method: "card" })).toBe("玉山綜存・刷卡");
    expect(paymentLabel(accounts, "expense", { accountId: 3, method: "epay" })).toBe("玉山綜存・電子支付");
    expect(paymentLabel(accounts, "expense", { accountId: 1, method: "cash" })).toBe("現金");
    expect(paymentLabel(accounts, "income", { accountId: 2, method: "card" })).toBe("存入 郵局");
  });
});

describe("entersHomeAmount", () => {
  const jpyBank = { id: 4, name: "日圓活存", icon: null, currency: "JPY", isCash: false };
  const all = [...accounts, jpyBank];

  it("從台幣銀行帳戶用電子支付付外幣時，要輸入實際扣的台幣金額", () => {
    expect(entersHomeAmount(all, "expense", { accountId: 3, method: "epay" }, "JPY")).toBe(true);
  });

  it.each([
    ["刷卡付外幣（估算）", "expense", { accountId: 3, method: "card" }, "JPY"],
    ["電子支付付台幣", "expense", { accountId: 3, method: "epay" }, "TWD"],
    ["從外幣帳戶付（換匯成本）", "expense", { accountId: 4, method: "epay" }, "JPY"],
    ["收入", "income", { accountId: 3, method: "epay" }, "JPY"],
  ] as const)("%s不用", (_label, kind, payment, currency) => {
    expect(entersHomeAmount(all, kind, payment, currency)).toBe(false);
  });
});

describe("suggestedPayment", () => {
  it("帶入品項上次用的付款帳戶和付款方式", () => {
    expect(suggestedPayment(accounts, { accountId: 1, method: "cash" }, { accountId: 3, method: "transfer" }))
      .toEqual({ accountId: 3, method: "transfer" });
  });

  it("品項上次用電子支付時帶入電子支付", () => {
    expect(suggestedPayment(accounts, { accountId: 1, method: "cash" }, { accountId: 3, method: "epay" }))
      .toEqual({ accountId: 3, method: "epay" });
  });

  it("收入的品項沒有付款方式：換帳戶，付款方式照帳戶的規則", () => {
    expect(suggestedPayment(accounts, { accountId: 1, method: "cash" }, { accountId: 2, method: null }))
      .toEqual({ accountId: 2, method: "card" });
  });

  it("帳戶不在列表裡時不變", () => {
    const current = { accountId: 1, method: "cash" } as const;
    expect(suggestedPayment(accounts, current, { accountId: 99, method: "card" })).toBe(current);
  });
});

describe("editEntry", () => {
  const tx = expenseTransaction({ note: "和朋友", tags: [{ id: 1, name: "非必要" }] });

  it("帶入交易原本的內容", () => {
    expect(editEntry(tx, bootstrap)).toEqual({
      kind: "expense",
      expr: "120",
      item: "排骨便當",
      payment: { accountId: 2, method: "card" },
      categoryId: 11,
      note: "和朋友",
      date: "2026-10-18",
      tagIds: [1],
      transfer: { fromAccountId: 3, toAccountId: 1 },
      toExpr: "",
      currency: "TWD",
    });
  });

  it("外幣交易帶入原幣金額和幣別", () => {
    const ramen = { ...tx, amount: 38, isEstimate: true, foreign: { currency: "JPY" as const, amount: 180, rate: 0.2134 } };

    expect(editEntry(ramen, bootstrap)).toMatchObject({ expr: "180", currency: "JPY", toExpr: "" });
  });

  it("電子支付付外幣時，toExpr 帶入實際扣的台幣金額", () => {
    const paid = {
      ...tx,
      amount: 220,
      paymentMethod: "epay" as const,
      homeAmount: 220,
      foreign: { currency: "JPY" as const, amount: 1000, rate: 0.22 },
    };

    expect(editEntry(paid, bootstrap)).toMatchObject({ expr: "1000", toExpr: "220", currency: "JPY", payment: { method: "epay" } });
  });

  it("品項就是小類名時（沒填品項）留空，常用品項列的小類名才是選中的", () => {
    expect(editEntry({ ...tx, item: "午餐" }, bootstrap).item).toBe("");
  });

  it("收入沒有付款方式，照帳戶的規則補上，切回支出時才有值", () => {
    const salary = { ...tx, kind: "income" as const, paymentAccount: { id: 1, name: "現金" }, paymentMethod: null };

    expect(editEntry(salary, bootstrap).payment).toEqual({ accountId: 1, method: "cash" });
  });

  it("沒有備註時是空字串", () => {
    expect(editEntry({ ...tx, note: null }, bootstrap).note).toBe("");
  });
});

describe("轉帳", () => {
  it("預設從上次支出的付款帳戶轉到第一個別的帳戶", () => {
    expect(defaultTransfer(bootstrap)).toEqual({ fromAccountId: 3, toAccountId: 1 });
    expect(defaultTransfer({ ...bootstrap, paymentDefaults: { ...bootstrap.paymentDefaults, expense: { accountId: 1, method: "cash" } } }))
      .toEqual({ fromAccountId: 1, toAccountId: 2 });
  });

  it("轉出和轉入相同時說明原因", () => {
    expect(transferProblem(accounts, { fromAccountId: 2, toAccountId: 2 })).toBe("轉出和轉入不能是同一個帳戶");
    expect(transferProblem(accounts, { fromAccountId: 2, toAccountId: 1 })).toBeNull();
  });

  it("兩個帳戶幣別不同時是兌換，可以送出；兩個都是外幣帳戶時不行", () => {
    const withJpy = [
      ...accounts,
      { id: 4, name: "現金（JPY）", icon: null, currency: "JPY", isCash: true },
      { id: 5, name: "現金（USD）", icon: null, currency: "USD", isCash: true },
    ];

    expect(transferProblem(withJpy, { fromAccountId: 2, toAccountId: 4 })).toBeNull();
    expect(transferProblem(withJpy, { fromAccountId: 4, toAccountId: 5 })).toBe("外幣帳戶之間不能直接兌換，請經過台幣帳戶");
    expect(exchangeCurrencies(withJpy, { fromAccountId: 2, toAccountId: 4 })).toEqual({ from: "TWD", to: "JPY" });
    expect(exchangeCurrencies(withJpy, { fromAccountId: 2, toAccountId: 1 })).toBeNull();
  });

  it("同幣別的外幣帳戶之間是一般轉帳，金額是原幣", () => {
    const withJpy = [
      ...accounts,
      { id: 4, name: "現金（JPY）", icon: null, currency: "JPY", isCash: true },
      { id: 6, name: "日圓零錢", icon: null, currency: "JPY", isCash: true },
    ];

    expect(transferProblem(withJpy, { fromAccountId: 4, toAccountId: 6 })).toBeNull();
    expect(exchangeCurrencies(withJpy, { fromAccountId: 4, toAccountId: 6 })).toBeNull();
    expect(transferCurrency(withJpy, { fromAccountId: 4, toAccountId: 6 })).toBe("JPY");
    expect(transferCurrency(withJpy, { fromAccountId: 2, toAccountId: 1 })).toBe("TWD");
  });

  it("編輯轉帳時帶入轉出、轉入帳戶，沒有小類", () => {
    const tx: Transaction = {
      id: "t",
      kind: "transfer",
      date: "2026-10-18",
      item: "",
      note: null,
      amount: 3000,
      fromAccount: { id: 2, name: "郵局" },
      toAccount: { id: 1, name: "現金" },
      exchange: null,
      foreign: null,
      fxGainLoss: null,
      tags: [],
      status: "pending",
      source: "web",
      version: 1,
      createdAt: "2026-10-18T04:00:00.000Z",
      updatedAt: "2026-10-18T04:00:00.000Z",
    };

    expect(editEntry(tx, bootstrap)).toMatchObject({
      kind: "transfer",
      expr: "3000",
      toExpr: "",
      categoryId: null,
      transfer: { fromAccountId: 2, toAccountId: 1 },
    });

    // 兌換改的是付出和換到的金額。
    const exchange: Transaction = {
      ...tx,
      amount: 14500,
      exchange: { from: { currency: "TWD", amount: 14500 }, to: { currency: "JPY", amount: 50000 }, rate: 0.29 },
    };
    expect(editEntry(exchange, bootstrap)).toMatchObject({ expr: "14500", toExpr: "50000" });

    // 同幣別外幣帳戶之間的轉帳改的是原幣金額。
    const moved: Transaction = { ...tx, amount: 8700, foreign: { currency: "JPY", amount: 30000, rate: 0.29 } };
    expect(editEntry(moved, bootstrap)).toMatchObject({ expr: "30000", toExpr: "" });
  });

  it("收入可以存入外幣帳戶", () => {
    const withJpy = { ...bootstrap, paymentAccounts: [...accounts, { id: 4, name: "現金（JPY）", icon: null, currency: "JPY", isCash: true }] };

    expect(initialEntry("?kind=income&account=4", withJpy).payment.accountId).toBe(4);
  });
});

describe("categoryChoices", () => {
  const cat = (id: number, name: string, uses = 0, isSystem = false) => ({ id, name, icon: null, color: "#c2703d", isSystem, uses });
  const withCategories: Bootstrap = {
    ...bootstrap,
    expenseGroups: [
      { id: 1, name: "飲食", icon: null, color: null, categories: [cat(11, "早餐"), cat(12, "午餐", 5)] },
      { id: 2, name: "其他", icon: null, color: null, categories: [cat(21, "雜項", 2), cat(22, "未記錄的現金支出", 9, true)] },
    ],
    incomeGroups: [
      { id: 3, name: "薪水", icon: null, color: null, categories: [cat(31, "薪資")] },
      { id: 4, name: "其他", icon: null, color: null, categories: [cat(41, "家人給", 1)] },
    ],
  };

  it("依最近 90 天的筆數排序，不分大類，系統小類不列出", () => {
    expect(categoryChoices(withCategories, "expense").map((c) => c.id)).toEqual([12, 21, 11]);
  });

  it("筆數一樣時照大類和建立的順序", () => {
    const unused: Bootstrap = {
      ...withCategories,
      expenseGroups: withCategories.expenseGroups.map((g) => ({ ...g, categories: g.categories.map((c) => ({ ...c, uses: 0 })) })),
    };

    expect(categoryChoices(unused, "expense").map((c) => c.id)).toEqual([11, 12, 21]);
  });

  it("收入一樣依筆數排序", () => {
    expect(categoryChoices(withCategories, "income").map((c) => c.id)).toEqual([41, 31]);
  });

  it("編輯記在封存小類上的舊交易時，那個小類排在最後，還選得到", () => {
    const archived = { id: 99, name: "舊小類", icon: null, color: "#3f6fa3" };

    expect(categoryChoices(withCategories, "expense", { kind: "expense", category: archived }).map((c) => c.id)).toEqual([
      12, 21, 11, 99,
    ]);
    expect(categoryChoices(withCategories, "income", { kind: "expense", category: archived }).map((c) => c.id)).toEqual([41, 31]);
    expect(
      categoryChoices(withCategories, "expense", { kind: "expense", category: { ...archived, id: 11 } }).map((c) => c.id),
    ).toEqual([12, 21, 11]);
  });

  describe("預設小類（#72）", () => {
    it("新增時預設選圖示格的第一個，也就是最常用的小類", () => {
      expect(defaultCategory(withCategories, "expense")).toBe(12);
      expect(defaultCategory(withCategories, "income")).toBe(41);
    });

    it("還沒有任何小類時是 null", () => {
      expect(defaultCategory(bootstrap, "expense")).toBeNull();
    });

    it("記帳頁的初始值帶著預設小類，kind=income 時選收入的", () => {
      expect(initialEntry("", withCategories).categoryId).toBe(12);
      expect(initialEntry("?kind=income", withCategories).categoryId).toBe(41);
    });
  });
});
