import { describe, expect, it } from "vitest";
import { resolveFields } from "../src/transaction-fields";
import type { CategorizedTransaction, TransactionFields, TransferTransaction } from "../src/transactions";

// 欄位組成規則的表格測試（#107）：新增（current 是 null）和修改共用 resolveFields。

const LUNCH = 10;
const SALARY = 11;
const TWD_BANK = 1;
const TWD_CASH = 2;
const JPY_BANK = 3;
const USD_BANK = 4;

const TRANSFER_HAS_NO_CATEGORY = "轉帳沒有小類、付款帳戶、付款方式和實際台幣金額，請改用轉出和轉入帳戶";
const CATEGORIZED_HAS_NO_TRANSFER = "支出和收入沒有轉出、轉入帳戶和換到的金額";
const TRANSFER_HAS_NO_CURRENCY = "轉帳沒有幣別，金額的幣別就是轉出和轉入帳戶的幣別";

const base = {
  id: "tx",
  date: "2021-03-04",
  item: "拉麵",
  note: "和朋友",
  tags: [{ id: 7, name: "旅行" }],
  status: "cleared" as const,
  source: "web" as const,
  version: 1,
  createdAt: "",
  updatedAt: "",
};

const account = (id: number) => ({ id, name: `帳戶 ${id}` });
const category = (id: number) => ({ id, name: `小類 ${id}`, icon: null, color: null });

/** 台幣銀行帳戶刷卡付的台幣支出。 */
const twdExpense: CategorizedTransaction = {
  ...base,
  kind: "expense",
  amount: 250,
  isEstimate: false,
  foreign: null,
  category: category(LUNCH),
  paymentAccount: account(TWD_BANK),
  paymentMethod: "card",
  homeAmount: null,
};

/** 台幣銀行帳戶用電子支付付日圓 1000，實際扣台幣 220。 */
const epayExpense: CategorizedTransaction = {
  ...twdExpense,
  amount: 220,
  foreign: { currency: "JPY", amount: 1000, rate: 0.22 },
  paymentMethod: "epay",
  homeAmount: 220,
};

/** 台幣 3000 換日圓 13000。 */
const exchange: TransferTransaction = {
  ...base,
  kind: "transfer",
  item: "換日圓",
  amount: 3000,
  fromAccount: account(TWD_BANK),
  toAccount: account(JPY_BANK),
  exchange: { from: { currency: "TWD", amount: 3000 }, to: { currency: "JPY", amount: 13000 }, rate: 0.23 },
  foreign: null,
  fxGainLoss: null,
};

const common = { date: "2021-03-04", item: "午餐", amount: 120 };

describe("新增：沒帶的欄位用預設值", () => {
  it.each([
    [
      "支出",
      { kind: "expense", ...common, categoryId: LUNCH },
      {
        kind: "expense", ...common, note: null, tagIds: [], categoryId: LUNCH, paymentAccountId: null, paymentMethod: null,
        currency: "TWD", homeAmount: null,
      },
    ],
    [
      "收入",
      { kind: "income", ...common, categoryId: SALARY },
      {
        kind: "income", ...common, note: null, tagIds: [], categoryId: SALARY, paymentAccountId: null, paymentMethod: null,
        currency: "TWD", homeAmount: null,
      },
    ],
    [
      "轉帳",
      { kind: "transfer", ...common, fromAccountId: TWD_BANK, toAccountId: TWD_CASH },
      { kind: "transfer", ...common, note: null, tagIds: [], fromAccountId: TWD_BANK, toAccountId: TWD_CASH, toAmount: null },
    ],
  ] as [string, Partial<TransactionFields>, unknown][])("%s", (_name, provided, expected) => {
    expect(resolveFields(provided, null)).toEqual(expected);
  });

  it("帶了的欄位照用", () => {
    const provided: Partial<TransactionFields> = {
      kind: "expense", ...common, note: "備註", tagIds: [7], categoryId: LUNCH, paymentAccountId: TWD_BANK,
      paymentMethod: "epay", currency: "JPY", homeAmount: 30,
    };
    expect(resolveFields(provided, null)).toEqual(provided);
  });

  it("轉帳的付款帳戶、付款方式和實際台幣金額是 null 時等於沒帶", () => {
    const provided: Partial<TransactionFields> = {
      kind: "transfer", ...common, fromAccountId: TWD_BANK, toAccountId: TWD_CASH,
      paymentAccountId: null, paymentMethod: null, homeAmount: null,
    };
    expect(resolveFields(provided, null)).toMatchObject({ kind: "transfer", toAmount: null });
  });
});

describe("新增：互斥欄位和必填欄位", () => {
  const transfer = { kind: "transfer", ...common, fromAccountId: TWD_BANK, toAccountId: TWD_CASH } as const;
  const expense = { kind: "expense", ...common, categoryId: LUNCH } as const;
  const income = { kind: "income", ...common, categoryId: SALARY } as const;

  it.each([
    ["轉帳帶小類", { ...transfer, categoryId: LUNCH }, TRANSFER_HAS_NO_CATEGORY],
    ["轉帳帶付款帳戶", { ...transfer, paymentAccountId: TWD_BANK }, TRANSFER_HAS_NO_CATEGORY],
    ["轉帳帶付款方式", { ...transfer, paymentMethod: "cash" }, TRANSFER_HAS_NO_CATEGORY],
    ["轉帳帶實際台幣金額", { ...transfer, homeAmount: 100 }, TRANSFER_HAS_NO_CATEGORY],
    ["轉帳帶幣別", { ...transfer, currency: "TWD" }, TRANSFER_HAS_NO_CURRENCY],
    ["支出帶轉出帳戶", { ...expense, fromAccountId: TWD_BANK }, CATEGORIZED_HAS_NO_TRANSFER],
    ["支出帶轉入帳戶", { ...expense, toAccountId: TWD_BANK }, CATEGORIZED_HAS_NO_TRANSFER],
    ["收入帶換到的金額", { ...income, toAmount: 100 }, CATEGORIZED_HAS_NO_TRANSFER],
    ["支出帶 null 的換到的金額", { ...expense, toAmount: null }, CATEGORIZED_HAS_NO_TRANSFER],
    ["收入帶付款方式", { ...income, paymentMethod: "cash" }, "收入沒有付款方式"],
    ["沒帶種類", { ...common, categoryId: LUNCH }, "種類只有支出（expense）、收入（income）、轉帳（transfer）"],
    ["沒帶交易日", { ...expense, date: undefined }, "交易日必須是 YYYY-MM-DD 格式的日期"],
    ["沒帶品項", { ...expense, item: undefined }, "品項必須是字串"],
    ["沒帶金額", { ...expense, amount: undefined }, "金額必須是大於 0 的數字，外幣最多兩位小數"],
    ["支出沒帶小類", { ...expense, categoryId: undefined }, "必須選擇小類"],
    ["轉帳沒帶轉出帳戶", { ...transfer, fromAccountId: undefined }, "必須選擇轉出帳戶"],
    ["轉帳沒帶轉入帳戶", { ...transfer, toAccountId: undefined }, "必須選擇轉入帳戶"],
  ] as [string, Partial<TransactionFields>, string][])("%s", (_name, provided, message) => {
    expect(() => resolveFields(provided, null)).toThrow(message);
  });
});

describe("修改：沒帶的欄位沿用原本的值", () => {
  it("支出", () => {
    expect(resolveFields({ item: "沾麵" }, twdExpense)).toEqual({
      kind: "expense", date: "2021-03-04", item: "沾麵", note: "和朋友", tagIds: [7], amount: 250, currency: "TWD",
      categoryId: LUNCH, paymentAccountId: TWD_BANK,
      // 付款方式沒帶時是 null，由 resolvePayment 沿用原本的付款方式或改用帳戶允許的。
      paymentMethod: null, homeAmount: null,
    });
  });

  it("轉帳", () => {
    expect(resolveFields({ note: null }, exchange)).toEqual({
      kind: "transfer", date: "2021-03-04", item: "換日圓", note: null, tagIds: [7], amount: 3000,
      fromAccountId: TWD_BANK, toAccountId: JPY_BANK, toAmount: 13000,
    });
  });

  it("支出可以改成收入", () => {
    expect(resolveFields({ kind: "income", categoryId: SALARY }, twdExpense)).toMatchObject({ kind: "income", categoryId: SALARY });
  });
});

describe("修改：擋下的情況", () => {
  it.each([
    ["轉帳改成支出", exchange, { kind: "expense" }, "轉帳不能改成支出或收入，支出和收入也不能改成轉帳"],
    ["支出改成轉帳", twdExpense, { kind: "transfer" }, "轉帳不能改成支出或收入，支出和收入也不能改成轉帳"],
    ["轉帳帶小類", exchange, { categoryId: LUNCH }, TRANSFER_HAS_NO_CATEGORY],
    ["轉帳帶 null 的付款帳戶", exchange, { paymentAccountId: null }, TRANSFER_HAS_NO_CATEGORY],
    ["轉帳帶幣別", exchange, { currency: "JPY" }, TRANSFER_HAS_NO_CURRENCY],
    ["支出帶換到的金額", twdExpense, { toAmount: 100 }, CATEGORIZED_HAS_NO_TRANSFER],
    ["改成收入時帶付款方式", twdExpense, { kind: "income", paymentMethod: "card" }, "收入沒有付款方式"],
    ["換幣別沒帶金額", twdExpense, { currency: "JPY" }, "換幣別時要一起帶金額"],
    ["外幣改回台幣沒帶金額", epayExpense, { currency: "TWD" }, "換幣別時要一起帶金額"],
  ] as [string, CategorizedTransaction | TransferTransaction, Partial<TransactionFields>, string][])(
    "%s",
    (_name, current, provided, message) => {
      expect(() => resolveFields(provided, current)).toThrow(message);
    },
  );

  it("換幣別時帶了金額就可以", () => {
    expect(resolveFields({ currency: "JPY", amount: 1000 }, twdExpense)).toMatchObject({ currency: "JPY", amount: 1000 });
  });
});

describe("修改：換到的金額", () => {
  it.each([
    ["帳戶沒換時沿用", {}, 13000],
    ["只改付出的金額也沿用", { amount: 3100 }, 13000],
    ["換了轉入帳戶就不沿用", { toAccountId: USD_BANK }, null],
    ["換了轉出帳戶就不沿用", { fromAccountId: TWD_CASH }, null],
    ["帶了就用帶的", { toAccountId: USD_BANK, toAmount: 95 }, 95],
    ["帶 null 就是 null", { toAmount: null }, null],
  ] as [string, Partial<TransactionFields>, number | null][])("%s", (_name, provided, toAmount) => {
    expect(resolveFields(provided, exchange)).toMatchObject({ toAmount });
  });
});

describe("修改：電子支付的實際台幣金額", () => {
  it.each([
    ["幣別、付款帳戶都沒換，仍是電子支付時沿用", { item: "沾麵" }, 220],
    ["改了原幣金額也沿用", { amount: 1200 }, 220],
    ["帶了電子支付也沿用", { paymentMethod: "epay" }, 220],
    ["換了幣別就不沿用", { currency: "USD", amount: 10 }, null],
    ["換了付款帳戶就不沿用", { paymentAccountId: TWD_CASH }, null],
    ["改成刷卡就不沿用", { paymentMethod: "card" }, null],
    ["帶了就用帶的", { homeAmount: 230 }, 230],
  ] as [string, Partial<TransactionFields>, number | null][])("%s", (_name, provided, homeAmount) => {
    expect(resolveFields(provided, epayExpense)).toMatchObject({ homeAmount });
  });

  it("原本不是電子支付時不沿用", () => {
    expect(resolveFields({ item: "沾麵" }, twdExpense)).toMatchObject({ homeAmount: null });
  });
});

describe("修改：金額", () => {
  it.each([
    ["外幣交易沒帶金額時沿用原幣金額", epayExpense, {}, 1000],
    ["台幣交易沿用台幣金額", twdExpense, {}, 250],
    ["兌換沿用付出的金額", exchange, {}, 3000],
    ["帶了就用帶的", epayExpense, { amount: 1500 }, 1500],
  ] as [string, CategorizedTransaction | TransferTransaction, Partial<TransactionFields>, number][])(
    "%s",
    (_name, current, provided, amount) => {
      expect(resolveFields(provided, current)).toMatchObject({ amount });
    },
  );
});
