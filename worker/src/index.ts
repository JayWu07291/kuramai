import { Hono } from "hono";
import { HTTPException } from "hono/http-exception";
import { validator } from "hono/validator";
import { loadBootstrap } from "./accounts";
import type { Bindings } from "./env";
import { ApiError, validationError } from "./errors";
import { loadMonthlySummary } from "./summary";
import { createTag } from "./tags";
import { createTransaction, listTransactionsOfMonth } from "./transactions";
import { parseMonth, parseNewTag, parseNewTransaction } from "./validation";

const app = new Hono<{ Bindings: Bindings }>()
  .basePath("/api")
  .get("/bootstrap", async (c) => c.json(await loadBootstrap(c.env.DB)))
  .get(
    "/transactions",
    validator("query", (query) => parseMonth(query)),
    async (c) => {
      const { month } = c.req.valid("query");
      return c.json({ transactions: await listTransactionsOfMonth(c.env.DB, month) });
    },
  )
  .get(
    "/summary",
    validator("query", (query) => parseMonth(query)),
    async (c) => c.json(await loadMonthlySummary(c.env.DB, c.req.valid("query").month)),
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
