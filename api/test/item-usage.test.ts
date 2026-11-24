import { beforeEach, describe, expect, it } from "vitest";
import commitRequest from "../../api-examples/commit-request.json";
import settingsRequest from "../../api-examples/commit-request-settings.json";
import itemUsage200 from "../../api-examples/item-usage-200.json";
import { api, errorCode, postJson } from "./helpers";
import { resetLedger } from "./ledger";

beforeEach(() => resetLedger(commitRequest.ledgerVersion));

type Use = {
  kind?: "expense" | "income";
  item: string;
  date: string;
  createdAt: string;
  amount?: number;
  subcategory?: string;
  account?: string;
  method?: string | null;
  deleted?: boolean;
};

function rowsOf(use: Use) {
  const id = crypto.randomUUID();
  const kind = use.kind ?? "expense";
  const amount = use.amount ?? 100_000;
  const account = use.account ?? "cash";
  const method = kind === "income" ? null : (use.method ?? "cash");
  const subcategory = use.subcategory ?? (kind === "income" ? "salary" : "lunch");
  const input = {
    kind,
    date: use.date,
    item: use.item,
    merchantId: "",
    note: "",
    subcategoryId: subcategory,
    paymentAccountId: account,
    ...(method ? { paymentMethod: method } : {}),
    amount,
    currency: "TWD",
    marketRate: null,
  };
  const sign = kind === "income" ? 1 : -1;
  const posting = (payment_account_id: string | null, subcategory_id: string | null, value: number) => ({
    tx_id: id,
    payment_account_id,
    subcategory_id,
    amount: value,
    orig_currency: null,
    orig_amount: null,
    fx_rate: null,
    is_estimate: false,
  });
  return {
    id,
    transaction: {
      id,
      kind,
      date: use.date,
      item: use.item,
      merchant_id: null,
      note: null,
      payment_method: method,
      created_at: use.createdAt,
      updated_at: use.createdAt,
      deleted_at: use.deleted ? use.createdAt : null,
      actual_amount: null,
      input,
      pending_fill: false,
    },
    postings: [posting(null, subcategory, -sign * amount), posting(account, null, sign * amount)],
  };
}

async function send(targets: { txId: string; version: null }[], rows: Record<string, unknown[]>) {
  const { ledgerVersion } = (await (await api("/payment-accounts")).json()) as {
    ledgerVersion: number;
  };
  const res = await postJson("/commit", {
    commitId: crypto.randomUUID(),
    ledgerVersion,
    targets,
    rows,
  });
  expect(res.status, await res.clone().text()).toBe(200);
}

async function record(...uses: Use[]) {
  const rows = uses.map(rowsOf);
  await send(
    rows.map((r) => ({ txId: r.id, version: null })),
    {
      transactions: rows.map((r) => r.transaction),
      postings: rows.flatMap((r) => r.postings),
    },
  );
}

type Item = {
  item: string;
  last_date: string | null;
  count: number;
  last_created_at: string | null;
  last_amount: number | null;
  last_currency: string | null;
  last_payment_account_id: string | null;
  last_payment_method: string | null;
  hidden: boolean;
};

type Usage = {
  ledgerVersion: number;
  items: Item[];
  last_payment: typeof itemUsage200.last_payment;
};

const usage = async (subcategory: string, since: string) => {
  const res = await api(`/item-usage?subcategory=${subcategory}&since=${since}`);
  expect(res.status).toBe(200);
  const body = (await res.json()) as Usage;
  return { ...body, items: [...body.items].sort((a, b) => (a.item < b.item ? -1 : 1)) };
};

const itemOf = async (item: string, since = "2026-01-01", subcategory = "lunch") =>
  (await usage(subcategory, since)).items.find((i) => i.item === item);

describe("GET /api/item-usage", () => {
  it("回應符合讀取範例", async () => {
    expect((await postJson("/commit", commitRequest)).status).toBe(200);
    expect((await postJson("/commit", settingsRequest)).status).toBe(200);
    await record(
      {
        item: "牛肉麵",
        date: "2026-11-05",
        createdAt: "2026-11-05T04:00:00Z",
        amount: 150_000,
      },
      {
        item: "牛肉麵",
        date: "2026-11-10",
        createdAt: "2026-11-12T01:00:00Z",
        amount: 160_000,
        account: "esun",
        method: "card",
      },
      {
        kind: "income",
        item: "十一月薪資",
        date: "2026-11-05",
        createdAt: "2026-11-05T09:00:00Z",
        amount: 30_000_000,
        account: "esun",
      },
    );
    expect(await usage("lunch", "2026-08-15")).toEqual(itemUsage200);
  });

  it("最後使用的交易日是最晚的交易日", async () => {
    await record(
      { item: "便當", date: "2026-11-03", createdAt: "2026-11-03T04:00:00Z" },
      { item: "便當", date: "2026-11-09", createdAt: "2026-11-02T04:00:00Z" },
    );
    expect((await itemOf("便當"))?.last_date).toBe("2026-11-09");
  });

  it("上次的金額、付款帳戶和付款方式來自建立時間最晚的交易，它的交易日較早時也一樣", async () => {
    await record(
      {
        item: "便當",
        date: "2026-11-09",
        createdAt: "2026-11-09T04:00:00Z",
        amount: 90_000,
      },
      {
        item: "便當",
        date: "2026-11-01",
        createdAt: "2026-11-10T04:00:00Z",
        amount: 120_000,
        account: "esun",
        method: "epay",
      },
    );
    expect(await itemOf("便當")).toMatchObject({
      last_created_at: "2026-11-10T04:00:00Z",
      last_amount: 120_000,
      last_currency: "TWD",
      last_payment_account_id: "esun",
      last_payment_method: "epay",
    });
  });

  it("起算日當天的交易算 1 次，前一天的不算", async () => {
    await record(
      { item: "便當", date: "2026-08-14", createdAt: "2026-08-14T04:00:00Z" },
      { item: "便當", date: "2026-08-15", createdAt: "2026-08-15T04:00:00Z" },
    );
    expect((await itemOf("便當", "2026-08-15"))?.count).toBe(1);
  });

  it("全域上次使用的付款帳戶和付款方式，支出和收入各 1 組，收入沒有付款方式", async () => {
    await record(
      {
        item: "便當",
        date: "2026-11-09",
        createdAt: "2026-11-09T04:00:00Z",
        account: "cash",
        method: "cash",
      },
      {
        item: "早餐",
        subcategory: "breakfast",
        date: "2026-11-01",
        createdAt: "2026-11-10T04:00:00Z",
        account: "esun",
        method: "transfer",
      },
      {
        kind: "income",
        item: "薪資",
        date: "2026-11-05",
        createdAt: "2026-11-05T04:00:00Z",
        account: "cash",
      },
      {
        kind: "income",
        item: "獎金",
        date: "2026-11-02",
        createdAt: "2026-11-06T04:00:00Z",
        account: "esun",
      },
    );
    expect((await usage("lunch", "2026-08-15")).last_payment).toEqual({
      expense: { payment_account_id: "esun", payment_method: "transfer" },
      income: { payment_account_id: "esun" },
    });
  });

  it("沒有交易時，全域上次使用是 null", async () => {
    expect((await usage("lunch", "2026-08-15")).last_payment).toEqual({
      expense: null,
      income: null,
    });
  });

  it("刪除的交易不算", async () => {
    await record(
      {
        item: "便當",
        date: "2026-11-09",
        createdAt: "2026-11-09T04:00:00Z",
        amount: 90_000,
      },
      {
        item: "便當",
        date: "2026-11-10",
        createdAt: "2026-11-10T04:00:00Z",
        amount: 120_000,
        account: "esun",
        method: "card",
        deleted: true,
      },
      {
        item: "早餐",
        date: "2026-11-10",
        createdAt: "2026-11-10T04:00:00Z",
        deleted: true,
      },
    );
    const got = await usage("lunch", "2026-08-15");
    expect(got.items.map((i) => i.item)).toEqual(["便當"]);
    expect(got.items[0]).toMatchObject({
      count: 1,
      last_date: "2026-11-09",
      last_amount: 90_000,
    });
    expect(got.last_payment.expense).toEqual({
      payment_account_id: "cash",
      payment_method: "cash",
    });
  });

  it("別的子類別和沒有品項的交易不在列表中", async () => {
    await record(
      {
        item: "早餐",
        subcategory: "breakfast",
        date: "2026-11-09",
        createdAt: "2026-11-09T04:00:00Z",
      },
      { item: "", date: "2026-11-09", createdAt: "2026-11-09T05:00:00Z" },
    );
    expect((await usage("lunch", "2026-08-15")).items).toEqual([]);
  });

  it("有偏好但沒用過的品項也出現，隱藏的品項標成隱藏", async () => {
    await record({
      item: "便當",
      date: "2026-11-09",
      createdAt: "2026-11-09T04:00:00Z",
    });
    await send([], {
      item_preferences: [
        {
          subcategory_id: "lunch",
          item: "便當",
          hidden: true,
          updated_at: "2026-11-12T09:00:00Z",
        },
        {
          subcategory_id: "lunch",
          item: "沙拉",
          hidden: false,
          updated_at: "2026-11-12T09:00:00Z",
        },
        {
          subcategory_id: "dinner",
          item: "火鍋",
          hidden: true,
          updated_at: "2026-11-12T09:00:00Z",
        },
      ],
    });
    const items = (await usage("lunch", "2026-08-15")).items;
    expect(items.map((i) => [i.item, i.hidden, i.count])).toEqual([
      ["便當", true, 1],
      ["沙拉", false, 0],
    ]);
  });

  it("子類別或起算日格式不對時回 400", async () => {
    for (const query of ["since=2026-08-15", "subcategory=lunch", "subcategory=lunch&since=2026-8-15", "subcategory=&since=2026-08-15"]) {
      const res = await api(`/item-usage?${query}`);
      expect(res.status, query).toBe(400);
      expect(await errorCode(res)).toBe("VALIDATION_ERROR");
    }
  });
});
