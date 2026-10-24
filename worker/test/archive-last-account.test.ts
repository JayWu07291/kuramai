import { expect, it } from "vitest";
import { api } from "./helpers";

const patch = (id: number, body: unknown) =>
  api(`/accounts/${id}`, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

it("不能封存最後一個沒有封存的付款帳戶", async () => {
  const { paymentAccounts }: any = await (await api("/bootstrap")).json();
  const [last, ...others] = paymentAccounts;
  for (const a of others) expect((await patch(a.id, { archived: true })).status).toBe(200);

  const res = await patch(last.id, { archived: true });

  expect(res.status).toBe(409);
  expect(((await res.json()) as any).error.code).toBe("LAST_PAYMENT_ACCOUNT");
  for (const a of others) await patch(a.id, { archived: false });
});
