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

export const deviceSource = (): Source => (matchMedia("(pointer: coarse)").matches ? "mobile" : "web");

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
  const body = (await res.json().catch(() => null)) as (ErrorBody & { current?: Transaction }) | null;
  throw new ApiFailure(body?.error?.message ?? `伺服器錯誤（${res.status}）`, res.status, body?.current);
}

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

export const updateTransaction = async (id: string, json: TransactionPatch) =>
  unwrap(await client.api.transactions[":id"].$patch({ param: { id }, json }));

export const deleteTransaction = async (id: string, json: { version: number; source: Source }) =>
  unwrap(await client.api.transactions[":id"].$delete({ param: { id }, json }));

export const fetchFxRate = async (currency: Currency, date: string) =>
  unwrap(await client.api.fx.$get({ query: { currency, date } }));

export const createTag = async (name: string) => unwrap(await client.api.tags.$post({ json: { name } }));

export const fetchSuggestions = async (categoryId: number) =>
  unwrap(await client.api.suggestions.$get({ query: { category: String(categoryId) } }));

export const setItemHidden = async (categoryId: number, item: string, hidden: boolean) =>
  unwrap(await client.api["item-preferences"].$put({ json: { categoryId, item, hidden } }));

export const fetchBalances = async () => unwrap(await client.api.accounts.balances.$get());

export const createPaymentAccount = async (json: NewPaymentAccount) =>
  unwrapAs<AccountBalance>(await client.api.accounts.$post({ json }));

export const updatePaymentAccount = async (id: number, json: PaymentAccountPatch) =>
  unwrapAs<AccountBalance>(await client.api.accounts[":id"].$patch({ param: { id: String(id) }, json }));

export const fetchCategories = async () => unwrap(await client.api.accounts.categories.$get());

export const createCategory = async (json: NewCategory) =>
  unwrapAs<ManagedCategory>(await client.api.accounts.$post({ json }));

export const updateCategory = async (id: number, json: CategoryPatch) =>
  unwrapAs<ManagedCategory>(await client.api.accounts[":id"].$patch({ param: { id: String(id) }, json }));

export const setOpeningBalance = async (id: number, amount: number, date: string, origAmount: number | null = null) =>
  unwrap(
    await client.api.accounts[":id"]["opening-balance"].$put({
      param: { id: String(id) },
      json: { amount, origAmount, date, source: deviceSource() },
    }),
  );

export const fetchFxCost = async (id: number, date: string, tx?: string) =>
  unwrap(
    await client.api.accounts[":id"]["fx-cost"].$get({
      param: { id: String(id) },
      query: (tx ? { date, tx } : { date }) as { date: string; tx: string },
    }),
  );

export const countCash = async (id: number, actualAmount: number, date: string, dryRun: boolean) =>
  unwrap(
    await client.api.accounts[":id"]["cash-count"].$post({
      param: { id: String(id) },
      json: { actualAmount, date, dryRun, source: deviceSource() },
    }),
  );

export const recountCash = async (id: string, version: number, actualAmount: number, date: string, dryRun: boolean) =>
  unwrap(
    await client.api.transactions[":id"]["cash-count"].$put({
      param: { id },
      json: { actualAmount, date, version, dryRun, source: deviceSource() },
    }),
  );
