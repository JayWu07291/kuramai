import { Hono } from "hono";
import { HTTPException } from "hono/http-exception";
import { validator } from "hono/validator";
import { requireAccess, sameSitePath } from "./access";
import { loadBootstrap } from "./accounts";
import { countCash, recountCash } from "./cash-count";
import { categoryKind, createCategory, deleteAccount, fixedGroup, listCategories, updateCategory } from "./categories";
import type { Currency } from "./currency";
import type { Bindings } from "./env";
import { fillPendingEstimates, rateFor } from "./fx";
import { fxCostAt } from "./fx-cost";
import { ApiError, validationError } from "./errors";
import { createPaymentAccount, listBalances, requireBalance, setOpeningBalance, updatePaymentAccount } from "./payment-accounts";
import { loadSuggestions, saveItemPreference } from "./suggestions";
import { loadMonthlySummary } from "./summary";
import { createTag } from "./tags";
import { listTransactionsOfMonth, requireTransaction } from "./transaction-read";
import {
  createTransaction, deleteTransaction, updateTransaction,
} from "./transactions";
import {
  parseAccountId, parseAccountPatch, parseCashCount, parseCategoryPatch, parseFxCostQuery, parseFxQuery, parseItemPreference, parseMonth, parseNewAccount, parseNewTag,
  parseNewTransaction, parseOpeningBalance, parsePaymentAccountPatch, parseRecount, parseSuggestionQuery, parseTransactionDelete,
  parseTransactionPatch,
} from "./validation";

const app = new Hono<{ Bindings: Bindings }>()
  .basePath("/api")
  // 每個 API 都要通過 Access 登入驗證，找不到的路徑也一樣。
  .use(requireAccess)
  // PWA 發現 Access 登入過期時整頁導到這裡：Access 先帶去登入，回來後走到這裡，再轉回原本的畫面。
  .get("/auth/login", (c) => c.redirect(sameSitePath(c.req.query("next"))))
  .get("/bootstrap", async (c) => c.json(await loadBootstrap(c.env.DB)))
  .get("/accounts/balances", async (c) => {
    await fillPendingEstimates(c.env.DB);
    return c.json({ accounts: await listBalances(c.env.DB) });
  })
  .get("/accounts/categories", async (c) => c.json(await listCategories(c.env.DB)))
  .post(
    "/accounts",
    validator("json", (body) => parseNewAccount(body)),
    async (c) => {
      const input = c.req.valid("json");
      if ("parentId" in input) return c.json(await createCategory(c.env.DB, input), 201);
      return c.json(await createPaymentAccount(c.env.DB, input), 201);
    },
  )
  // 付款帳戶和小類共用這個路徑；大類是固定的，不能修改。
  .patch(
    "/accounts/:id",
    validator("param", (param) => parseAccountId(param)),
    validator("json", (body) => parseAccountPatch(body)),
    async (c) => {
      const { id } = c.req.valid("param");
      const body = c.req.valid("json");
      const kind = await categoryKind(c.env.DB, id);
      if (kind === "group") throw fixedGroup();
      if (kind === "category") return c.json(await updateCategory(c.env.DB, id, parseCategoryPatch(body)));
      return c.json(await updatePaymentAccount(c.env.DB, id, parsePaymentAccountPatch(body)));
    },
  )
  .delete(
    "/accounts/:id",
    validator("param", (param) => parseAccountId(param)),
    async (c) => deleteAccount(c.env.DB, c.req.valid("param").id),
  )
  .put(
    "/accounts/:id/opening-balance",
    validator("param", (param) => parseAccountId(param)),
    validator("json", (body) => parseOpeningBalance(body)),
    async (c) => c.json(await setOpeningBalance(c.env.DB, c.req.valid("param").id, c.req.valid("json"))),
  )
  // 現金盤點：dryRun 只預覽；差額不是 0 時記下一筆交易，回傳 201。
  .post(
    "/accounts/:id/cash-count",
    validator("param", (param) => parseAccountId(param)),
    validator("json", (body) => parseCashCount(body)),
    async (c) => {
      const result = await countCash(c.env.DB, c.req.valid("param").id, c.req.valid("json"));
      return c.json(result, result.transactionId ? 201 : 200);
    },
  )
  // 記帳頁顯示「≈ NT$2,504・換匯成本」用：外幣帳戶在交易日之前，這個幣別的原幣餘額和換匯成本。
  .get(
    "/accounts/:id/fx-cost",
    validator("param", (param) => parseAccountId(param)),
    validator("query", (query) => parseFxCostQuery(query)),
    async (c) => {
      const { id } = c.req.valid("param");
      const { date, tx } = c.req.valid("query");
      const account = await requireBalance(c.env.DB, id);
      if (!account.foreign) throw new ApiError(400, "NOT_FOREIGN_ACCOUNT", "只有外幣帳戶有換匯成本");
      const currency = account.currency as Currency;
      return c.json({ currency, date, ...(await fxCostAt(c.env.DB, id, currency, date, tx)) });
    },
  )
  .get(
    "/transactions",
    validator("query", (query) => parseMonth(query)),
    async (c) => {
      const { month } = c.req.valid("query");
      await fillPendingEstimates(c.env.DB);
      return c.json({ transactions: await listTransactionsOfMonth(c.env.DB, month) });
    },
  )
  .get(
    "/summary",
    validator("query", (query) => parseMonth(query)),
    async (c) => {
      await fillPendingEstimates(c.env.DB);
      return c.json(await loadMonthlySummary(c.env.DB, c.req.valid("query").month));
    },
  )
  // 記帳頁即時顯示估算金額用：1 單位外幣在交易日等於多少台幣。
  .get(
    "/fx",
    validator("query", (query) => parseFxQuery(query)),
    async (c) => {
      const { currency, date } = c.req.valid("query");
      const rate = await rateFor(c.env.DB, currency, date);
      if (rate === null) throw new ApiError(503, "FX_UNAVAILABLE", "暫時抓不到匯率，存檔後會再補算");
      return c.json({ currency, date, rate });
    },
  )
  .get(
    "/suggestions",
    validator("query", (query) => parseSuggestionQuery(query)),
    async (c) => c.json(await loadSuggestions(c.env.DB, c.req.valid("query").category)),
  )
  .put(
    "/item-preferences",
    validator("json", (body) => parseItemPreference(body)),
    async (c) => c.json(await saveItemPreference(c.env.DB, c.req.valid("json"))),
  )
  .post(
    "/transactions",
    validator("json", (body) => parseNewTransaction(body)),
    async (c) => {
      const input = c.req.valid("json");
      const { transaction, created } = await createTransaction(c.env.DB, input);
      return c.json(transaction, created ? 201 : 200);
    },
  )
  .get("/transactions/:id", async (c) => {
    await fillPendingEstimates(c.env.DB);
    return c.json(await requireTransaction(c.env.DB, c.req.param("id")));
  })
  .patch(
    "/transactions/:id",
    validator("json", (body) => parseTransactionPatch(body)),
    async (c) => c.json(await updateTransaction(c.env.DB, c.req.param("id"), c.req.valid("json"))),
  )
  // 修改現金盤點：改實際金額和盤點日，dryRun 只預覽；重算出的差額是 0 時刪除這筆盤點。
  .put(
    "/transactions/:id/cash-count",
    validator("json", (body) => parseRecount(body)),
    async (c) => c.json(await recountCash(c.env.DB, c.req.param("id"), c.req.valid("json"))),
  )
  .delete(
    "/transactions/:id",
    validator("json", (body) => parseTransactionDelete(body)),
    async (c) => c.json(await deleteTransaction(c.env.DB, c.req.param("id"), c.req.valid("json"))),
  )
  .post(
    "/tags",
    validator("json", (body) => parseNewTag(body)),
    async (c) => {
      const { tag, created } = await createTag(c.env.DB, c.req.valid("json").name);
      return c.json(tag, created ? 201 : 200);
    },
  );

app.notFound((c) => c.json(new ApiError(404, "NOT_FOUND", "找不到這個 API").toBody(), 404));

app.onError((err, c) => {
  if (err instanceof ApiError) return c.json(err.toBody(), err.status);
  if (err instanceof HTTPException && err.status < 500) {
    return c.json(validationError(err.message).toBody(), err.status);
  }
  console.error(err);
  return c.json(new ApiError(500, "INTERNAL_ERROR", "伺服器發生錯誤").toBody(), 500);
});

export type AppType = typeof app;
export default app;
