import { Hono } from "hono";
import { HTTPException } from "hono/http-exception";
import { requireAccess } from "./access";
import { requireApiVersion } from "./api-version";
import { validator } from "hono/validator";
import { writeCommit } from "./commit";
import type { Bindings } from "./env";
import { readExport } from "./export";
import { ApiError, validationError } from "./errors";
import { parseItemUsageQuery, parseSince, readItemUsage } from "./item-usage";
import { readMonthlySummary } from "./monthly-summary";
import { listBalances, listCategories, listMerchants, listPaymentAccounts, listTags } from "./settings";
import { readSubcategoryUses } from "./subcategory-uses";
import {
  listAccountTransactions,
  listEstimateTransactions,
  listFxTransactions,
  listTransactionsOfMonth,
  parseAccountId,
  parseForeignCurrency,
  parseMonth,
  parseTransactionIds,
  readTransactions,
} from "./transactions";
import { parseCommit } from "./validation";

const app = new Hono<{ Bindings: Bindings }>()
  .basePath("/api")
  .use(requireAccess)
  .use(requireApiVersion)
  .get("/transactions", async (c) => c.json(await listTransactionsOfMonth(c.env.DB, parseMonth(c.req.query("month")))))
  .get("/fx-transactions", async (c) => c.json(await listFxTransactions(c.env.DB, parseForeignCurrency(c.req.query("currency")))))
  .get("/account-transactions", async (c) => c.json(await listAccountTransactions(c.env.DB, parseAccountId(c.req.query("account")))))
  .get("/estimate-transactions", async (c) => c.json(await listEstimateTransactions(c.env.DB)))
  .get("/transactions-by-id", async (c) => c.json(await readTransactions(c.env.DB, parseTransactionIds(c.req.queries("id") ?? []))))
  .get("/monthly-summary", async (c) => c.json(await readMonthlySummary(c.env.DB, parseMonth(c.req.query("month")))))
  .get("/payment-accounts", async (c) => c.json(await listPaymentAccounts(c.env.DB)))
  .get("/categories", async (c) => c.json(await listCategories(c.env.DB)))
  .get("/tags", async (c) => c.json(await listTags(c.env.DB)))
  .get("/merchants", async (c) => c.json(await listMerchants(c.env.DB)))
  .get("/item-usage", async (c) => {
    const { subcategory, since } = parseItemUsageQuery(c.req.query("subcategory"), c.req.query("since"));
    return c.json(await readItemUsage(c.env.DB, subcategory, since));
  })
  .get("/subcategory-uses", async (c) => c.json(await readSubcategoryUses(c.env.DB, parseSince(c.req.query("since")))))
  .get("/balances", async (c) => c.json(await listBalances(c.env.DB)))
  .get("/export", async (c) => c.json(await readExport(c.env.DB)))
  .post(
    "/commit",
    validator("json", (body) => parseCommit(body)),
    async (c) => c.json(await writeCommit(c.env.DB, c.req.valid("json"))),
  );

app.onError((err, c) => {
  if (err instanceof ApiError) return c.json(err.toBody(), err.status);
  if (err instanceof HTTPException && err.status < 500) {
    return c.json(validationError(err.message).toBody(), err.status);
  }
  console.error(err);
  return c.json(new ApiError(500, "INTERNAL_ERROR", "伺服器發生錯誤").toBody(), 500);
});

export default app;
