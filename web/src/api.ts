import { hc } from "hono/client";
import { accessFetch } from "./access-login";
import type { ErrorBody } from "../../worker/src/errors";
import type { AppType } from "../../worker/src/index";
import type { CategoryPatch, ManagedCategory, NewCategory } from "../../worker/src/categories";
import type { AccountBalance, NewPaymentAccount, PaymentAccountPatch } from "../../worker/src/payment-accounts";
import type { Currency } from "../../worker/src/currency";
import type { NewTransaction, Source, Transaction, TransactionPatch } from "../../worker/src/transactions";

export type { Bootstrap, Category, CategoryGroup, PaymentAccount } from "../../worker/src/accounts";
export type { Currency } from "../../worker/src/currency";
export type { CategoryPatch, ManagedCategory, ManagedGroup, NewCategory } from "../../worker/src/categories";
export type { PaymentMethod } from "../../worker/src/payment";
export type { FxState } from "../../worker/src/fx-cost";
export type { AccountBalance } from "../../worker/src/payment-accounts";
export type { ItemSuggestion, SuggestedPayment, Suggestions } from "../../worker/src/suggestions";
export type { MonthlySummary } from "../../worker/src/summary";
export type { Tag } from "../../worker/src/tags";
export type {
  CashCountTransaction, CategoryKind, CategorizedTransaction, EntryTransaction, Kind, NewTransaction, Source, Transaction,
  TransferTransaction,
} from "../../worker/src/transactions";

const client = hc<AppType>(location.origin, {
  fetch: accessFetch({
    fetch: (input, init) => fetch(input, init),
    here: () => location,
    assign: (url) => location.assign(url),
    storage: sessionStorage,
    now: Date.now,
  }),
});

/** 記帳的裝置，也是稽核紀錄的操作者：觸控螢幕算手機。 */
export const deviceSource = (): Source => (matchMedia("(pointer: coarse)").matches ? "mobile" : "web");

/**
 * API 回傳的錯誤；status 讓同步模組分辨要不要重送（4xx 不重送）。
 * current 是 409 VERSION_CONFLICT 附上的伺服器目前版本，同步模組拿它讓使用者選要保留哪一版。
 */
export class ApiFailure extends Error {
  constructor(
    message: string,
    readonly status: number,
    readonly current?: Transaction,
  ) {
    super(message);
  }
}

async function unwrap<T>(res: { ok: boolean; status: number; json(): Promise<T> }): Promise<T> {
  if (res.ok) return res.json();
  // 5xx 可能不是 JSON（例如 Cloudflare 的錯誤頁），仍要帶著 status 丟出。
  const body = (await res.json().catch(() => null)) as (ErrorBody & { current?: Transaction }) | null;
  throw new ApiFailure(body?.error?.message ?? `伺服器錯誤（${res.status}）`, res.status, body?.current);
}

/** 回傳型別是聯集的路徑（付款帳戶和小類共用）：呼叫的地方知道會拿到哪一種。 */
const unwrapAs = <T>(res: { ok: boolean; status: number; json(): Promise<unknown> }) =>
  unwrap(res as { ok: boolean; status: number; json(): Promise<T> });

export const fetchBootstrap = async () => unwrap(await client.api.bootstrap.$get());

export const fetchTransactions = async (month: string) =>
  unwrap(await client.api.transactions.$get({ query: { month } }));

export const fetchSummary = async (month: string) =>
  unwrap(await client.api.summary.$get({ query: { month } }));

export const createTransaction = async (json: NewTransaction) =>
  unwrap(await client.api.transactions.$post({ json }));

export const fetchTransaction = async (id: string) =>
  unwrap(await client.api.transactions[":id"].$get({ param: { id } }));

/** 修改交易：必須帶目前的 version，版本不符時伺服器回傳 409。 */
export const updateTransaction = async (id: string, json: TransactionPatch) =>
  unwrap(await client.api.transactions[":id"].$patch({ param: { id }, json }));

export const deleteTransaction = async (id: string, json: { version: number; source: Source }) =>
  unwrap(await client.api.transactions[":id"].$delete({ param: { id }, json }));

/** 1 單位外幣在交易日等於多少台幣；抓不到時伺服器回傳 503。 */
export const fetchFxRate = async (currency: Currency, date: string) =>
  unwrap(await client.api.fx.$get({ query: { currency, date } }));

export const createTag = async (name: string) => unwrap(await client.api.tags.$post({ json: { name } }));

export const fetchSuggestions = async (categoryId: number) =>
  unwrap(await client.api.suggestions.$get({ query: { category: String(categoryId) } }));

export const setItemHidden = async (categoryId: number, item: string, hidden: boolean) =>
  unwrap(await client.api["item-preferences"].$put({ json: { categoryId, item, hidden } }));

/** 帳戶頁：各付款帳戶的餘額，封存的排在最後。 */
export const fetchBalances = async () => unwrap(await client.api.accounts.balances.$get());

// POST 和 PATCH /api/accounts 由付款帳戶和支出小類共用，回傳的型別要看送出的是哪一種。
export const createPaymentAccount = async (json: NewPaymentAccount) =>
  unwrapAs<AccountBalance>(await client.api.accounts.$post({ json }));

/** 改名、封存或取消封存付款帳戶。 */
export const updatePaymentAccount = async (id: number, json: PaymentAccountPatch) =>
  unwrapAs<AccountBalance>(await client.api.accounts[":id"].$patch({ param: { id: String(id) }, json }));

/** 分類管理：支出和收入的每個大類和底下所有小類，包含封存的。 */
export const fetchCategories = async () => unwrap(await client.api.accounts.categories.$get());

export const createCategory = async (json: NewCategory) =>
  unwrapAs<ManagedCategory>(await client.api.accounts.$post({ json }));

/** 改名、換圖示和顏色、搬到別的大類、封存或取消封存小類。 */
export const updateCategory = async (id: number, json: CategoryPatch) =>
  unwrapAs<ManagedCategory>(await client.api.accounts[":id"].$patch({ param: { id: String(id) }, json }));

/** 設定期初餘額和切換日；再設定一次是修改同一筆。外幣帳戶另外帶原幣金額，amount 是它的台幣成本。 */
export const setOpeningBalance = async (id: number, amount: number, date: string, origAmount: number | null = null) =>
  unwrap(
    await client.api.accounts[":id"]["opening-balance"].$put({
      param: { id: String(id) },
      json: { amount, origAmount, date, source: deviceSource() },
    }),
  );

/** 外幣帳戶在交易日之前的原幣餘額和換匯成本；編輯交易時帶它的 id，不算它自己。 */
export const fetchFxCost = async (id: number, date: string, tx?: string) =>
  unwrap(
    await client.api.accounts[":id"]["fx-cost"].$get({
      param: { id: String(id) },
      // 不是編輯時不帶 tx；query 的型別取自伺服器檢查後的值，tx 一定在。
      query: (tx ? { date, tx } : { date }) as { date: string; tx: string },
    }),
  );

/** 現金盤點：dryRun 只回傳帳上餘額和差額；不是 dryRun 時差額不是 0 就記下一筆交易。 */
export const countCash = async (id: number, actualAmount: number, date: string, dryRun: boolean) =>
  unwrap(
    await client.api.accounts[":id"]["cash-count"].$post({
      param: { id: String(id) },
      json: { actualAmount, date, dryRun, source: deviceSource() },
    }),
  );

/**
 * 修改現金盤點：改實際金額和盤點日，差額由伺服器依帳上餘額重算；dryRun 只預覽。
 * 重算出的差額是 0 時伺服器刪掉這筆盤點，回傳的 transactionId 是 null。
 */
export const recountCash = async (id: string, version: number, actualAmount: number, date: string, dryRun: boolean) =>
  unwrap(
    await client.api.transactions[":id"]["cash-count"].$put({
      param: { id },
      json: { actualAmount, date, version, dryRun, source: deviceSource() },
    }),
  );
