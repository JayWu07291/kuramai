import { SELF } from "cloudflare:test";

export const api = (path: string, init?: RequestInit) => SELF.fetch(`https://kuramai.test/api${path}`, init);

export const postJson = (path: string, body: unknown) =>
  api(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

export const errorCode = async (res: Response) => ((await res.json()) as { error: { code: string } }).error.code;
