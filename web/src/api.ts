import { hc } from "hono/client";
import type { ErrorBody } from "../../worker/src/errors";
import type { AppType } from "../../worker/src/index";
import type { NewPaymentAccount, PaymentAccountPatch } from "../../worker/src/payment-accounts";
import type { NewTransaction, Source, Transaction, TransactionPatch } from "../../worker/src/transactions";

export type { Bootstrap, Category, PaymentAccount } from "../../worker/src/accounts";
export type { PaymentMethod } from "../../worker/src/payment";
export type { AccountBalance } from "../../worker/src/payment-accounts";
export type { ItemSuggestion, SuggestedPayment, Suggestions } from "../../worker/src/suggestions";
export type { MonthlySummary } from "../../worker/src/summary";
export type { Tag } from "../../worker/src/tags";
export type {
  CategoryKind, CategorizedTransaction, Kind, NewTransaction, Source, Transaction, TransferTransaction,
} from "../../worker/src/transactions";

const client = hc<AppType>(location.origin);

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

export const createTag = async (name: string) => unwrap(await client.api.tags.$post({ json: { name } }));

export const fetchSuggestions = async (categoryId: number) =>
  unwrap(await client.api.suggestions.$get({ query: { category: String(categoryId) } }));

export const setItemHidden = async (categoryId: number, item: string, hidden: boolean) =>
  unwrap(await client.api["item-preferences"].$put({ json: { categoryId, item, hidden } }));

/** 帳戶頁：各付款帳戶的餘額，封存的排在最後。 */
export const fetchBalances = async () => unwrap(await client.api.accounts.balances.$get());

export const createPaymentAccount = async (json: NewPaymentAccount) => unwrap(await client.api.accounts.$post({ json }));

/** 改名、封存或取消封存付款帳戶。 */
export const updatePaymentAccount = async (id: number, json: PaymentAccountPatch) =>
  unwrap(await client.api.accounts[":id"].$patch({ param: { id: String(id) }, json }));

/** 設定期初餘額和切換日；再設定一次是修改同一筆。 */
export const setOpeningBalance = async (id: number, amount: number, date: string) =>
  unwrap(
    await client.api.accounts[":id"]["opening-balance"].$put({
      param: { id: String(id) },
      json: { amount, date, source: deviceSource() },
    }),
  );
