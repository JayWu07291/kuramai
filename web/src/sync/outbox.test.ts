import { describe, expect, it } from "vitest";
import { openOutbox } from "./outbox";

const change = (id: string) => ({ type: "create" as const, id, body: { id, amount: 87 } });

describe("outbox", () => {
  it("排入的變更在重新開啟後仍在 outbox 裡，待送數量正確", async () => {
    const name = `outbox-${crypto.randomUUID()}`;
    const first = await openOutbox(name);
    await first.enqueue(change("a"));
    await first.enqueue(change("b"));
    first.close();

    const reopened = await openOutbox(name);

    expect(await reopened.pendingCount()).toBe(2);
    reopened.close();
  });
});
