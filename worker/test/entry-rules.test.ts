import { describe, expect, it } from "vitest";
import { type AccountSummary, entryRule } from "../src/entry-rules";

const twdCash: AccountSummary = { id: 1, name: "現金", currency: "TWD", isCash: true };
const twdBank: AccountSummary = { id: 2, name: "郵局", currency: "TWD", isCash: false };
const jpyCash: AccountSummary = { id: 3, name: "現金（JPY）", currency: "JPY", isCash: true };
const jpyBank: AccountSummary = { id: 4, name: "玉山日圓活存", currency: "JPY", isCash: false };
const usdCash: AccountSummary = { id: 5, name: "現金（USD）", currency: "USD", isCash: true };

const twdCashLock = { currency: "TWD", reason: "付款帳戶是現金，只能記台幣", fixed: false };
const jpyCashLock = { currency: "JPY", reason: "付款帳戶是現金（JPY），幣別固定為 JPY", fixed: true };
const jpyBankLock = { currency: "JPY", reason: "付款帳戶是玉山日圓活存，幣別固定為 JPY", fixed: true };
const paidHome = { currency: "TWD", decimals: 0 };

describe("支出可以記的組合", () => {
  it.each([
    ["台幣現金用現金付台幣", twdCash, "cash", "TWD", "home", twdCashLock, 0, null],
    ["台幣銀行刷卡付台幣", twdBank, "card", "TWD", "home", null, 0, null],
    ["台幣銀行轉帳付台幣", twdBank, "transfer", "TWD", "home", null, 0, null],
    ["台幣銀行電子支付付台幣", twdBank, "epay", "TWD", "home", null, 0, null],
    ["台幣銀行刷卡付日圓是估算", twdBank, "card", "JPY", "estimate", null, 2, null],
    ["台幣銀行轉帳付美元是估算", twdBank, "transfer", "USD", "estimate", null, 2, null],
    ["台幣銀行電子支付付日圓照實記，第二個框是實際台幣金額", twdBank, "epay", "JPY", "paid", null, 2, paidHome],
    ["日圓現金付日圓依換匯成本", jpyCash, "cash", "JPY", "fxCost", jpyCashLock, 2, null],
    ["日圓活存刷卡依換匯成本", jpyBank, "card", "JPY", "fxCost", jpyBankLock, 2, null],
    ["日圓活存轉帳依換匯成本", jpyBank, "transfer", "JPY", "fxCost", jpyBankLock, 2, null],
    ["日圓活存電子支付依換匯成本，不用輸入台幣", jpyBank, "epay", "JPY", "fxCost", jpyBankLock, 2, null],
  ] as const)("%s", (_label, account, method, currency, mode, lock, decimals, second) => {
    expect(entryRule({ kind: "expense", account, method, currency })).toEqual({
      ok: true, mode, lock, currency, decimals, second,
    });
  });
});

describe("收入可以記的組合", () => {
  it.each([
    ["存進台幣現金", twdCash, "TWD", "home", { ...twdCashLock, reason: "存入帳戶是現金，只能記台幣" }, 0],
    ["存進台幣銀行", twdBank, "TWD", "home", null, 0],
    ["外幣存進台幣銀行是估算", twdBank, "JPY", "estimate", null, 2],
    ["存進日圓現金依換匯成本", jpyCash, "JPY", "fxCost", { ...jpyCashLock, reason: "存入帳戶是現金（JPY），幣別固定為 JPY" }, 2],
    ["存進日圓活存依換匯成本", jpyBank, "JPY", "fxCost", { ...jpyBankLock, reason: "存入帳戶是玉山日圓活存，幣別固定為 JPY" }, 2],
  ] as const)("%s", (_label, account, currency, mode, lock, decimals) => {
    expect(entryRule({ kind: "income", account, method: null, currency })).toEqual({
      ok: true, mode, lock, currency, decimals, second: null,
    });
  });
});

describe("支出、收入不能記的組合", () => {
  it.each([
    ["台幣現金刷卡", "expense", twdCash, "card", "TWD", "INVALID_PAYMENT_METHOD", "現金帳戶只能用現金付款，不能用刷卡"],
    ["台幣現金轉帳", "expense", twdCash, "transfer", "TWD", "INVALID_PAYMENT_METHOD", "現金帳戶只能用現金付款，不能用轉帳"],
    ["外幣現金刷卡", "expense", jpyCash, "card", "JPY", "INVALID_PAYMENT_METHOD", "現金帳戶只能用現金付款，不能用刷卡"],
    ["外幣現金電子支付", "expense", jpyCash, "epay", "JPY", "INVALID_PAYMENT_METHOD", "現金帳戶只能用現金付款，不能用電子支付"],
    ["台幣銀行現金付款", "expense", twdBank, "cash", "TWD", "INVALID_PAYMENT_METHOD", "銀行帳戶只能刷卡、轉帳或電子支付，不能用現金"],
    ["外幣銀行現金付款", "expense", jpyBank, "cash", "JPY", "INVALID_PAYMENT_METHOD", "銀行帳戶只能刷卡、轉帳或電子支付，不能用現金"],
    ["台幣現金付外幣", "expense", twdCash, "cash", "JPY", "FOREIGN_CURRENCY_NOT_ALLOWED", "付款帳戶是現金，只能記台幣"],
    ["台幣現金收外幣", "income", twdCash, null, "USD", "FOREIGN_CURRENCY_NOT_ALLOWED", "存入帳戶是現金，只能記台幣"],
    ["日圓帳戶付台幣", "expense", jpyCash, "cash", "TWD", "CURRENCY_LOCKED", "付款帳戶是現金（JPY），幣別固定為 JPY"],
    ["日圓帳戶付美元", "expense", jpyBank, "card", "USD", "CURRENCY_LOCKED", "付款帳戶是玉山日圓活存，幣別固定為 JPY"],
    ["日圓帳戶收台幣", "income", jpyBank, null, "TWD", "CURRENCY_LOCKED", "存入帳戶是玉山日圓活存，幣別固定為 JPY"],
  ] as const)("%s", (_label, kind, account, method, currency, code, message) => {
    expect(entryRule({ kind, account, method, currency })).toEqual({ ok: false, code, message });
  });

  it("付款方式和幣別都不對時，先說付款方式", () => {
    expect(entryRule({ kind: "expense", account: jpyCash, method: "card", currency: "TWD" })).toMatchObject({
      code: "INVALID_PAYMENT_METHOD",
    });
  });
});

describe("轉帳", () => {
  it.each([
    ["台幣銀行轉到台幣現金", twdBank, twdCash, "transfer", "TWD", 0, null],
    ["台幣現金轉到台幣銀行", twdCash, twdBank, "transfer", "TWD", 0, null],
    ["同幣別外幣帳戶之間，金額是原幣", jpyBank, jpyCash, "moved", "JPY", 2, null],
    ["台幣銀行換日圓現金是兌換，第二個框是換到的日圓", twdBank, jpyCash, "exchange", "TWD", 0, { currency: "JPY", decimals: 2 }],
    ["台幣現金換日圓活存是兌換", twdCash, jpyBank, "exchange", "TWD", 0, { currency: "JPY", decimals: 2 }],
    ["日圓現金換回台幣，第二個框是換到的台幣", jpyCash, twdBank, "exchange", "JPY", 2, { currency: "TWD", decimals: 0 }],
  ] as const)("%s", (_label, from, to, mode, currency, decimals, second) => {
    expect(entryRule({ kind: "transfer", from, to })).toEqual({ ok: true, mode, lock: null, currency, decimals, second });
  });

  it.each([
    ["同一個帳戶", twdBank, twdBank, "SAME_ACCOUNT", "轉出和轉入不能是同一個帳戶"],
    ["同一個外幣帳戶", jpyCash, jpyCash, "SAME_ACCOUNT", "轉出和轉入不能是同一個帳戶"],
    ["日圓到美元", jpyCash, usdCash, "CURRENCY_MISMATCH", "不同外幣之間不能直接兌換，請經過台幣帳戶"],
    ["美元到日圓", usdCash, jpyBank, "CURRENCY_MISMATCH", "不同外幣之間不能直接兌換，請經過台幣帳戶"],
  ] as const)("%s不能轉帳", (_label, from, to, code, message) => {
    expect(entryRule({ kind: "transfer", from, to })).toEqual({ ok: false, code, message });
  });
});
