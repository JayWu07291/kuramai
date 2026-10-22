import { hc } from "hono/client";
import type { ErrorBody } from "../../worker/src/errors";
import type { AppType } from "../../worker/src/index";
import type { NewTransaction, Source, TransactionPatch } from "../../worker/src/transactions";

export type { Bootstrap, Category, PaymentAccount } from "../../worker/src/accounts";
export type { PaymentMethod } from "../../worker/src/payment";
export type { ItemSuggestion, SuggestedPayment, Suggestions } from "../../worker/src/suggestions";
export type { MonthlySummary } from "../../worker/src/summary";
export type { Tag } from "../../worker/src/tags";
export type { Kind, NewTransaction, Source, Transaction } from "../../worker/src/transactions";

const client = hc<AppType>(location.origin);

export class ApiFailure extends Error {}

async function unwrap<T>(res: { ok: boolean; json(): Promise<T> }): Promise<T> {
  const body = await res.json();
  if (!res.ok) throw new ApiFailure((body as ErrorBody).error.message);
  return body;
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
