import type { Category } from "../../worker/src/accounts";
import { type Currency, estimate, HOME_CURRENCY } from "../../worker/src/currency";
import type { MonthlySummary } from "../../worker/src/summary";
import type { Tag } from "../../worker/src/tags";
import type { NewTransaction, Transaction } from "../../worker/src/transactions";
import type { Change } from "./sync/sync";

export type MonthData = { summary: MonthlySummary; transactions: Transaction[] };

/**
 * 首頁加上還在排隊、伺服器還沒收到的變更：新增和修改後的交易依交易日插進列表（同一天排在最前面），
 * 換掉伺服器回傳的同一筆；刪除的從列表拿掉。月支出、月收入和結餘跟著調整。只算 summary 那個月份的交易。
 */
export function withQueued(data: MonthData, queued: Change[]): MonthData {
  // 同一筆排了好幾次（改了又改、改了又刪）時以最後一次為準；null 是刪除。
  const latest = new Map<string, Transaction | null>();
  for (const c of queued) {
    if (c.type === "delete") latest.set(c.id, null);
    else if (c.preview) latest.set(c.id, c.preview);
  }
  if (latest.size === 0) return data;

  const inMonth = (t: Transaction) => t.date.startsWith(`${data.summary.month}-`);
  const replaced = data.transactions.filter((t) => latest.has(t.id));
  const kept = data.transactions.filter((t) => !latest.has(t.id));
  const extra = [...latest.values()].filter((t): t is Transaction => t !== null && inMonth(t));

  // 新的在前；sort 是穩定的，同一天時排隊中的（後排入的在前）放在伺服器回傳的前面。
  const transactions = [...extra.reverse(), ...kept].sort((a, b) => b.date.localeCompare(a.date));
  const sum = (txs: Transaction[], kind: Transaction["kind"]) =>
    // 還沒估算出來的外幣交易和伺服器上一樣，先不算進彙總。
    txs.filter((t) => t.kind === kind).reduce((s, t) => s + (t.amount ?? 0), 0);
  const expense = data.summary.expense - sum(replaced, "expense") + sum(extra, "expense");
  const income = data.summary.income - sum(replaced, "income") + sum(extra, "income");
  return { transactions, summary: { ...data.summary, expense, income, balance: income - expense } };
}

/** 修改後、伺服器回傳之前先顯示的樣子：狀態、來源和建立時間不變，version 是送出成功後的版本。 */
export function editedPreview(original: Transaction, edited: Transaction): Transaction {
  return {
    ...edited,
    status: original.status,
    source: original.source,
    version: original.version + 1,
    createdAt: original.createdAt,
  };
}

/**
 * 還在排隊的新交易，在伺服器回傳之前先顯示的樣子；新交易在伺服器上也是未對帳。
 * 帳戶名稱和幣別從 accounts 找；支出和收入一定要有 category。外幣支出用記帳頁抓到的 rate 換算
 * （刷卡是市場匯率的估算；從外幣帳戶付是換匯成本，isEstimate 是 false），沒抓到時台幣金額先留空，和伺服器一樣。
 */
export function previewOf(
  body: NewTransaction,
  { category, accounts, tags, rate = null, isEstimate = true }: {
    category?: Category;
    accounts: { id: number; name: string; currency?: string }[];
    tags: Tag[];
    rate?: number | null;
    isEstimate?: boolean;
  },
  now: string,
): Transaction {
  const account = (id: number) => ({ id, name: accounts.find((a) => a.id === id)?.name ?? "" });
  const base = {
    id: body.id,
    date: body.date,
    item: body.item,
    note: body.note,
    tags: tags.filter((t) => body.tagIds.includes(t.id)),
    status: "pending" as const,
    source: body.source,
    version: 0,
    createdAt: now,
    updatedAt: now,
  };
  if (body.kind === "transfer") {
    const common = { ...base, kind: body.kind, fromAccount: account(body.fromAccountId), toAccount: account(body.toAccountId) };
    const currencyOf = (id: number) => (accounts.find((a) => a.id === id)?.currency ?? HOME_CURRENCY) as Currency;
    if (body.toAmount === null) {
      const currency = currencyOf(body.fromAccountId);
      if (currency === HOME_CURRENCY) return { ...common, amount: body.amount, exchange: null, foreign: null, fxGainLoss: null };
      // 同幣別外幣帳戶之間：台幣金額依換匯成本換算，還沒讀到時和伺服器一樣先記 0。
      const amount = rate === null ? 0 : estimate(body.amount, rate);
      return { ...common, amount, exchange: null, foreign: { currency, amount: body.amount, rate }, fxGainLoss: null };
    }
    // 兌換：台幣金額是台幣那一邊的金額。
    const from = { currency: currencyOf(body.fromAccountId), amount: body.amount };
    const to = { currency: currencyOf(body.toAccountId), amount: body.toAmount };
    const [home, foreign] = from.currency === HOME_CURRENCY ? [from, to] : [to, from];
    return { ...common, amount: home.amount, exchange: { from, to, rate: home.amount / foreign.amount }, foreign: null, fxGainLoss: null };
  }
  if (!category) throw new Error("支出和收入的預覽需要小類");
  if (body.paymentAccountId === null) throw new Error("預覽需要付款帳戶");
  // 電子支付付外幣照 App 顯示的實際台幣金額記，匯率 = 台幣 ÷ 原幣，不是估算。
  const { homeAmount } = body;
  const foreign =
    body.currency === HOME_CURRENCY
      ? null
      : { currency: body.currency, amount: body.amount, rate: homeAmount !== null ? homeAmount / body.amount : rate };
  return {
    ...base,
    kind: body.kind,
    amount: homeAmount ?? (foreign ? (rate === null ? null : estimate(body.amount, rate)) : body.amount),
    isEstimate: foreign !== null && homeAmount === null && isEstimate,
    foreign,
    category: { id: category.id, name: category.name, icon: category.icon, color: category.color },
    paymentAccount: account(body.paymentAccountId),
    paymentMethod: body.paymentMethod,
    homeAmount,
  };
}
