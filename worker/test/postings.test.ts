import { describe, expect, it } from "vitest";
import type { AuditSnapshot } from "../src/audit";
import type { FxValue } from "../src/fx-cost";
import type { PaymentMethod } from "../src/payment";
import {
  applyFxCost, decode, type DecodedFields, encode, type EntryFields, type LedgerPosting, type Lookups, rolesOf,
  snapshotOf, type StoredPosting,
} from "../src/postings";

// 分錄 codec 的表格測試（#105）：每一種版型都檢查往返、角色一致、套用換匯成本和快照。

const TWD_BANK = 1;
const TWD_CASH = 2;
const JPY_BANK = 3;
const JPY_CASH = 4;
const LUNCH = 10;
const SALARY = 11;
const UNRECORDED_CASH = 12;
const FX_GAIN_LOSS = 13;
const EQUITY = 20;

/** 帳戶的類型和幣別：模擬從 D1 讀回分錄時 JOIN 到的帳戶。 */
const ACCOUNTS: Record<number, Pick<StoredPosting, "accountType" | "accountCurrency">> = {
  [TWD_BANK]: { accountType: "asset", accountCurrency: "TWD" },
  [TWD_CASH]: { accountType: "asset", accountCurrency: "TWD" },
  [JPY_BANK]: { accountType: "asset", accountCurrency: "JPY" },
  [JPY_CASH]: { accountType: "asset", accountCurrency: "JPY" },
  [LUNCH]: { accountType: "expense", accountCurrency: "TWD" },
  [SALARY]: { accountType: "income", accountCurrency: "TWD" },
  [UNRECORDED_CASH]: { accountType: "expense", accountCurrency: "TWD" },
  [FX_GAIN_LOSS]: { accountType: "expense", accountCurrency: "TWD" },
  [EQUITY]: { accountType: "equity", accountCurrency: "TWD" },
};

const twd = (id: number) => ({ id, currency: "TWD" });
const jpy = (id: number) => ({ id, currency: "JPY" });

type Row = {
  name: string;
  fields: EntryFields;
  lookups?: Lookups;
  /** 交易表頭的付款方式和現金盤點的實際金額。 */
  paymentMethod?: PaymentMethod | null;
  actualAmount?: number | null;
  /** 編碼後解碼應得的欄位。 */
  decoded: DecodedFields;
  /**
   * 有外幣腳時套用的換匯成本，和套用後每個帳戶的台幣金額；沒有外幣腳時分錄不變。
   * 台幣金額固定的交易（台幣換外幣、期初餘額），換匯成本算出的就是那個固定的金額。
   */
  fx?: { value: FxValue; amounts: Record<number, number> };
  /** 寫入後（套用換匯成本之後）的稽核快照。 */
  snapshot: AuditSnapshot;
};

const HEADER = { date: "2026-10-01", item: "品項", note: null, tagIds: [3, 1] };
const COMMON_SNAPSHOT = { date: "2026-10-01", item: "品項", note: null, tagIds: [1, 3] };

const rows: Row[] = [
  {
    name: "台幣支出",
    fields: { kind: "expense", mode: "home", categoryId: LUNCH, account: twd(TWD_BANK), amount: 120, currency: "TWD", homeAmount: null },
    paymentMethod: "card",
    decoded: {
      kind: "expense", categoryId: LUNCH, paymentAccountId: TWD_BANK, paymentMethod: "card", amount: 120, currency: "TWD",
      homeAmount: null, home: 120, isEstimate: false, foreign: null,
    },
    snapshot: {
      kind: "expense", ...COMMON_SNAPSHOT, categoryId: LUNCH, paymentAccountId: TWD_BANK, paymentMethod: "card", amount: 120, currency: "TWD",
    },
  },
  {
    name: "台幣收入",
    fields: { kind: "income", mode: "home", categoryId: SALARY, account: twd(TWD_BANK), amount: 50000, currency: "TWD", homeAmount: null },
    decoded: {
      kind: "income", categoryId: SALARY, paymentAccountId: TWD_BANK, paymentMethod: null, amount: 50000, currency: "TWD",
      homeAmount: null, home: 50000, isEstimate: false, foreign: null,
    },
    snapshot: {
      kind: "income", ...COMMON_SNAPSHOT, categoryId: SALARY, paymentAccountId: TWD_BANK, paymentMethod: null, amount: 50000, currency: "TWD",
    },
  },
  {
    name: "估算金額的外幣支出",
    fields: { kind: "expense", mode: "estimate", categoryId: LUNCH, account: twd(TWD_BANK), amount: 1000, currency: "JPY", homeAmount: null },
    lookups: { rate: 0.2 },
    paymentMethod: "card",
    decoded: {
      kind: "expense", categoryId: LUNCH, paymentAccountId: TWD_BANK, paymentMethod: "card", amount: 1000, currency: "JPY",
      homeAmount: null, home: 200, isEstimate: true, foreign: { currency: "JPY", amount: 1000, rate: 0.2 },
    },
    snapshot: {
      kind: "expense", ...COMMON_SNAPSHOT, categoryId: LUNCH, paymentAccountId: TWD_BANK, paymentMethod: "card", amount: 1000, currency: "JPY",
    },
  },
  {
    name: "估算金額的外幣收入，還沒抓到匯率",
    fields: { kind: "income", mode: "estimate", categoryId: SALARY, account: twd(TWD_BANK), amount: 500, currency: "JPY", homeAmount: null },
    lookups: { rate: null },
    decoded: {
      kind: "income", categoryId: SALARY, paymentAccountId: TWD_BANK, paymentMethod: null, amount: 500, currency: "JPY",
      homeAmount: null, home: null, isEstimate: true, foreign: { currency: "JPY", amount: 500, rate: null },
    },
    snapshot: {
      kind: "income", ...COMMON_SNAPSHOT, categoryId: SALARY, paymentAccountId: TWD_BANK, paymentMethod: null, amount: 500, currency: "JPY",
    },
  },
  {
    name: "電子支付照實記",
    fields: { kind: "expense", mode: "paid", categoryId: LUNCH, account: twd(TWD_BANK), amount: 1000, currency: "JPY", homeAmount: 220 },
    paymentMethod: "epay",
    decoded: {
      kind: "expense", categoryId: LUNCH, paymentAccountId: TWD_BANK, paymentMethod: "epay", amount: 1000, currency: "JPY",
      homeAmount: 220, home: 220, isEstimate: false, foreign: { currency: "JPY", amount: 1000, rate: 0.22 },
    },
    snapshot: {
      kind: "expense", ...COMMON_SNAPSHOT, categoryId: LUNCH, paymentAccountId: TWD_BANK, paymentMethod: "epay", amount: 1000, currency: "JPY",
      homeAmount: 220,
    },
  },
  {
    name: "從外幣帳戶付款",
    fields: { kind: "expense", mode: "fxCost", categoryId: LUNCH, account: jpy(JPY_CASH), amount: 1000, currency: "JPY", homeAmount: null },
    paymentMethod: "cash",
    decoded: {
      kind: "expense", categoryId: LUNCH, paymentAccountId: JPY_CASH, paymentMethod: "cash", amount: 1000, currency: "JPY",
      homeAmount: null, home: null, isEstimate: false, foreign: { currency: "JPY", amount: 1000, rate: null },
    },
    fx: { value: { amount: -210, rate: 0.21, isEstimate: false }, amounts: { [JPY_CASH]: -210, [LUNCH]: 210 } },
    snapshot: {
      kind: "expense", ...COMMON_SNAPSHOT, categoryId: LUNCH, paymentAccountId: JPY_CASH, paymentMethod: "cash", amount: 1000, currency: "JPY",
    },
  },
  {
    name: "外幣收入",
    fields: { kind: "income", mode: "fxCost", categoryId: SALARY, account: jpy(JPY_BANK), amount: 500, currency: "JPY", homeAmount: null },
    decoded: {
      kind: "income", categoryId: SALARY, paymentAccountId: JPY_BANK, paymentMethod: null, amount: 500, currency: "JPY",
      homeAmount: null, home: null, isEstimate: false, foreign: { currency: "JPY", amount: 500, rate: null },
    },
    fx: { value: { amount: 105, rate: 0.21, isEstimate: true }, amounts: { [JPY_BANK]: 105, [SALARY]: -105 } },
    snapshot: {
      kind: "income", ...COMMON_SNAPSHOT, categoryId: SALARY, paymentAccountId: JPY_BANK, paymentMethod: null, amount: 500, currency: "JPY",
    },
  },
  {
    name: "台幣轉帳",
    fields: { kind: "transfer", mode: "transfer", from: twd(TWD_BANK), to: twd(TWD_CASH), amount: 3000, toAmount: null },
    decoded: {
      kind: "transfer", fromAccountId: TWD_BANK, toAccountId: TWD_CASH, amount: 3000, toAmount: null, home: 3000,
      exchange: null, foreign: null, fxGainLoss: null,
    },
    snapshot: { kind: "transfer", ...COMMON_SNAPSHOT, fromAccountId: TWD_BANK, toAccountId: TWD_CASH, amount: 3000 },
  },
  {
    name: "同幣別外幣帳戶之間的轉帳",
    fields: { kind: "transfer", mode: "moved", from: jpy(JPY_BANK), to: jpy(JPY_CASH), amount: 5000, toAmount: null },
    decoded: {
      kind: "transfer", fromAccountId: JPY_BANK, toAccountId: JPY_CASH, amount: 5000, toAmount: null, home: 0,
      exchange: null, foreign: { currency: "JPY", amount: 5000, rate: null }, fxGainLoss: null,
    },
    fx: { value: { amount: 1050, rate: 0.21, isEstimate: false }, amounts: { [JPY_CASH]: 1050, [JPY_BANK]: -1050 } },
    snapshot: { kind: "transfer", ...COMMON_SNAPSHOT, fromAccountId: JPY_BANK, toAccountId: JPY_CASH, amount: 5000 },
  },
  {
    name: "台幣換外幣",
    fields: { kind: "transfer", mode: "exchange", from: twd(TWD_BANK), to: jpy(JPY_BANK), amount: 3000, toAmount: 15000 },
    decoded: {
      kind: "transfer", fromAccountId: TWD_BANK, toAccountId: JPY_BANK, amount: 3000, toAmount: 15000, home: 3000,
      exchange: { from: { currency: "TWD", amount: 3000 }, to: { currency: "JPY", amount: 15000 }, rate: 0.2 },
      foreign: null, fxGainLoss: null,
    },
    fx: { value: { amount: 3000, rate: 0.2, isEstimate: false }, amounts: { [JPY_BANK]: 3000, [TWD_BANK]: -3000 } },
    snapshot: { kind: "transfer", ...COMMON_SNAPSHOT, fromAccountId: TWD_BANK, toAccountId: JPY_BANK, amount: 3000, toAmount: 15000 },
  },
  {
    name: "外幣換回台幣，有匯兌損益",
    fields: { kind: "transfer", mode: "exchange", from: jpy(JPY_BANK), to: twd(TWD_BANK), amount: 10000, toAmount: 2000 },
    lookups: { fxGainLossId: FX_GAIN_LOSS },
    decoded: {
      kind: "transfer", fromAccountId: JPY_BANK, toAccountId: TWD_BANK, amount: 10000, toAmount: 2000, home: 2000,
      exchange: { from: { currency: "JPY", amount: 10000 }, to: { currency: "TWD", amount: 2000 }, rate: 0.2 },
      foreign: null, fxGainLoss: null,
    },
    fx: { value: { amount: -2100, rate: 0.21, isEstimate: false }, amounts: { [JPY_BANK]: -2100, [TWD_BANK]: 2000, [FX_GAIN_LOSS]: 100 } },
    snapshot: { kind: "transfer", ...COMMON_SNAPSHOT, fromAccountId: JPY_BANK, toAccountId: TWD_BANK, amount: 10000, toAmount: 2000 },
  },
  {
    name: "台幣的現金盤點",
    fields: { kind: "cash_count", categoryId: UNRECORDED_CASH, account: twd(TWD_CASH), difference: 200 },
    actualAmount: 800,
    decoded: {
      kind: "cash_count", categoryId: UNRECORDED_CASH, accountId: TWD_CASH, actualAmount: 800, difference: 200, home: 200,
      isEstimate: false, foreign: null,
    },
    snapshot: { accountId: TWD_CASH, date: "2026-10-01", actualAmount: 800, bookBalance: 1000, amount: 200 },
  },
  {
    name: "外幣的現金盤點",
    fields: { kind: "cash_count", categoryId: UNRECORDED_CASH, account: jpy(JPY_CASH), difference: 500.5 },
    actualAmount: 3000,
    decoded: {
      kind: "cash_count", categoryId: UNRECORDED_CASH, accountId: JPY_CASH, actualAmount: 3000, difference: 500.5, home: null,
      isEstimate: false, foreign: { currency: "JPY", amount: 500.5, rate: null },
    },
    fx: { value: { amount: -105, rate: 0.21, isEstimate: false }, amounts: { [JPY_CASH]: -105, [UNRECORDED_CASH]: 105 } },
    snapshot: { accountId: JPY_CASH, date: "2026-10-01", actualAmount: 3000, bookBalance: 3500.5, amount: 500.5, homeAmount: 105 },
  },
  {
    name: "台幣帳戶的期初餘額",
    fields: { kind: "opening_balance", account: twd(TWD_BANK), equityId: EQUITY, amount: 5000, origAmount: null },
    decoded: { kind: "opening_balance", accountId: TWD_BANK, amount: 5000, origAmount: null },
    snapshot: { accountId: TWD_BANK, date: "2026-10-01", amount: 5000 },
  },
  {
    name: "外幣帳戶的期初餘額",
    fields: { kind: "opening_balance", account: jpy(JPY_BANK), equityId: EQUITY, amount: 2100, origAmount: 10000 },
    decoded: { kind: "opening_balance", accountId: JPY_BANK, amount: 2100, origAmount: 10000 },
    fx: { value: { amount: 2100, rate: 0.21, isEstimate: false }, amounts: { [JPY_BANK]: 2100, [EQUITY]: -2100 } },
    snapshot: { accountId: JPY_BANK, date: "2026-10-01", amount: 2100, origAmount: 10000 },
  },
];

const headerOf = (row: Row) => ({
  kind: row.fields.kind,
  paymentMethod: row.paymentMethod ?? null,
  actualAmount: row.actualAmount ?? null,
});

/** 寫進 D1 再讀回來：分錄加上帳戶的類型和幣別。 */
const stored = (postings: LedgerPosting[]): StoredPosting[] => postings.map((p) => ({ ...p, ...ACCOUNTS[p.accountId] }));

const sum = (postings: LedgerPosting[]) => postings.reduce((s, p) => s + p.amount, 0);

/** 編碼欄位在解碼結果裡的對應：帳戶從 { id, currency } 變成 id，其他照原樣。 */
function inputOf(fields: EntryFields): Partial<DecodedFields> {
  switch (fields.kind) {
    case "transfer": {
      const { kind, from, to, amount, toAmount } = fields;
      return { kind, fromAccountId: from.id, toAccountId: to.id, amount, toAmount };
    }
    case "cash_count": {
      const { kind, categoryId, account, difference } = fields;
      return { kind, categoryId, accountId: account.id, difference };
    }
    case "opening_balance": {
      const { kind, account, amount, origAmount } = fields;
      return { kind, accountId: account.id, amount, origAmount };
    }
    default: {
      const { kind, categoryId, account, amount, currency, homeAmount } = fields;
      return { kind, categoryId, paymentAccountId: account.id, amount, currency, homeAmount };
    }
  }
}

describe.each(rows)("$name", (row) => {
  it("往返：欄位編碼再解碼，得到原本的欄位", () => {
    const entry = encode(row.fields, row.lookups);

    const decoded = decode(headerOf(row), entry);

    expect(sum(entry.postings)).toBe(0);
    expect(decoded).toMatchObject(inputOf(row.fields));
    expect(decoded).toEqual(row.decoded);
  });

  it("角色一致：從讀回的分錄推出的角色，和編碼時給的相同", () => {
    const entry = encode(row.fields, row.lookups);

    expect(rolesOf(row.fields.kind, stored(entry.postings))).toEqual(entry.roles);
  });

  it("套用換匯成本：外幣腳和吸收差額的分錄改對，加總仍為 0，不改傳入的分錄", () => {
    const entry = encode(row.fields, row.lookups);
    const before = structuredClone(entry.postings);

    const applied = applyFxCost(entry, row.fx?.value ?? { amount: 999, rate: 9, isEstimate: true });

    expect(entry.postings).toEqual(before);
    expect(sum(applied)).toBe(0);
    if (!row.fx) {
      expect(applied).toEqual(before);
      return;
    }
    expect(Object.fromEntries(applied.map((p) => [p.accountId, p.amount]))).toEqual({
      ...Object.fromEntries(before.map((p) => [p.accountId, p.amount])),
      ...row.fx.amounts,
    });
    for (const p of applied.filter((p) => p.foreign)) {
      expect(p.foreign?.rate).toBe(row.fx.value.rate);
      expect(p.isEstimate).toBe(row.fx.value.isEstimate);
    }
  });

  it("快照：寫入後的快照，等於從 D1 讀回後的快照", () => {
    const entry = encode(row.fields, row.lookups);
    const written = row.fx ? applyFxCost(entry, row.fx.value) : entry.postings;
    const header = { ...HEADER, ...headerOf(row) };

    const afterWrite = snapshotOf(header, decode(header, { postings: written, roles: entry.roles }));
    const readBack = stored(written);
    const afterRead = snapshotOf(header, decode(header, { postings: readBack, roles: rolesOf(row.fields.kind, readBack) }));

    expect(afterWrite).toEqual(row.snapshot);
    expect(afterRead).toEqual(row.snapshot);
  });
});
