import { describe, expect, it } from "vitest";

// 登入過期時的重新登入（access-login.ts）靠兩件事，本機開發不經過 Access，壞了也看不出來（#53）。
const sources = import.meta.glob<string>(["./**/*.{ts,tsx}", "!./**/*.test.ts"], {
  query: "?raw",
  import: "default",
  eager: true,
});

describe("Access 重新登入的前提", () => {
  it("API 只透過 api.ts 的 client 呼叫，才會經過 accessFetch", () => {
    const allowed = new Set(["./api.ts", "./access-login.ts"]);
    const offenders = Object.entries(sources)
      .filter(([path]) => !allowed.has(path))
      .filter(([, code]) => /\bfetch\s*\(|\bhc\s*[<(]|new\s+XMLHttpRequest\b/.test(code))
      .map(([path]) => path);
    expect(offenders).toEqual([]);
  });

  it("service worker 不攔 /api/*，導到 /api/auth/login 時才會經過 Access", () => {
    const [config] = Object.values(
      import.meta.glob<string>("../vite.config.ts", { query: "?raw", import: "default", eager: true }),
    );
    expect(config).toContain("navigateFallbackDenylist: [/^\\/api\\//]");
  });
});
