import { env } from "cloudflare:test";
import { createLocalJWKSet, exportJWK, generateKeyPair, SignJWT, type CryptoKey } from "jose";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { type AccessVerifier, jwtVerifier, setAccessVerifier } from "../src/access";
import app from "../src/index";
import { api, errorCode } from "./helpers";

const TEAM = `https://${env.ACCESS_TEAM_DOMAIN}`;
let signingKey: CryptoKey;
let strangerKey: CryptoKey;
let restore: AccessVerifier;
let teamVerifier: AccessVerifier;

beforeAll(async () => {
  const pair = await generateKeyPair("RS256");
  signingKey = pair.privateKey;
  strangerKey = (await generateKeyPair("RS256")).privateKey;
  const jwk = { ...(await exportJWK(pair.publicKey)), kid: "team-key", alg: "RS256" };
  teamVerifier = jwtVerifier(() => createLocalJWKSet({ keys: [jwk] }));
  restore = setAccessVerifier(teamVerifier);
});
afterAll(() => setAccessVerifier(restore));

type Claims = { email?: string | null; common_name?: string; aud?: string; iss?: string; exp?: number | string };

function token(claims: Claims = {}, key: CryptoKey = signingKey) {
  const { email = "me@example.com", common_name, aud = env.ACCESS_AUD!, iss = TEAM, exp = "1h" } = claims;
  return new SignJWT({ ...(email === null ? {} : { email }), ...(common_name === undefined ? {} : { common_name }) })
    .setProtectedHeader({ alg: "RS256", kid: "team-key" })
    .setAudience(aud)
    .setIssuer(iss)
    .setIssuedAt()
    .setExpirationTime(exp)
    .sign(key);
}

const withJwt = async (claims?: Claims, key?: CryptoKey) =>
  api("/transactions?month=2026-11", { headers: { "Cf-Access-Jwt-Assertion": await token(claims, key) } });

describe("Access 登入驗證", () => {
  it("有效的 Access JWT 可以使用 API", async () => {
    expect((await withJwt()).status).toBe(200);
  });

  it("沒有 Access JWT 的請求回 401", async () => {
    const res = await api("/transactions?month=2026-11");
    expect(res.status).toBe(401);
    expect(await errorCode(res)).toBe("UNAUTHENTICATED");
  });

  it("aud 不是這個環境的 Access 應用程式時回 401", async () => {
    const res = await withJwt({ aud: "other-environment-aud" });
    expect(res.status).toBe(401);
    expect(await errorCode(res)).toBe("INVALID_ACCESS_TOKEN");
  });

  it("不是 Access 團隊公鑰簽的 JWT 回 401", async () => {
    expect((await withJwt({}, strangerKey)).status).toBe(401);
  });

  it("issuer 不是這個 Access 團隊時回 401", async () => {
    expect((await withJwt({ iss: "https://someone-else.cloudflareaccess.com" })).status).toBe(401);
  });

  it("過期的 JWT 回 401", async () => {
    expect((await withJwt({ exp: Math.floor(Date.now() / 1000) - 60 })).status).toBe(401);
  });

  it("email 不在白名單時回 403", async () => {
    const res = await withJwt({ email: "stranger@example.com" });
    expect(res.status).toBe(403);
    expect(await errorCode(res)).toBe("FORBIDDEN");
  });

  it("找不到的路徑也要先通過 Access", async () => {
    expect((await api("/nope")).status).toBe(401);
  });

  it("白名單的 email 不分大小寫", async () => {
    expect((await withJwt({ email: "Me@Example.COM" })).status).toBe(200);
  });

  it("不是 JWT 的字串回 401", async () => {
    const res = await api("/transactions?month=2026-11", { headers: { "Cf-Access-Jwt-Assertion": "not-a-jwt" } });
    expect(res.status).toBe(401);
    expect(await errorCode(res)).toBe("INVALID_ACCESS_TOKEN");
  });

  it.each(["ACCESS_TEAM_DOMAIN", "ACCESS_AUD", "ACCESS_ALLOWED_EMAILS"] as const)(
    "沒有設定 %s 時一律拒絕，合法的 JWT 也一樣",
    async (name) => {
      const request = new Request("https://kuramai.test/api/transactions", {
        headers: { "Cf-Access-Jwt-Assertion": await token() },
      });
      await expect(teamVerifier(request, { ...env, [name]: undefined })).rejects.toMatchObject({
        status: 500,
        code: "ACCESS_NOT_CONFIGURED",
      });
    },
  );
});

describe("本機開發的繞過", () => {
  const month = "/api/transactions?month=2026-11";
  const status = async (host: string, bypass: string | undefined) =>
    (await app.request(`http://${host}${month}`, {}, { ...env, ACCESS_DEV_BYPASS: bypass })).status;

  it.each(["localhost:8787", "127.0.0.1:8787", "[::1]:8787"])("%s 加上 ACCESS_DEV_BYPASS=true 時不用 JWT", async (host) => {
    expect(await status(host, "true")).toBe(200);
  });

  it("不是本機的網址不會繞過", async () => {
    expect(await status("kuramai.test", "true")).toBe(401);
  });

  it("本機但沒有設定 ACCESS_DEV_BYPASS 時不會繞過", async () => {
    expect(await status("localhost:8787", undefined)).toBe(401);
  });

  it.each(["1", "TRUE", "yes"])("ACCESS_DEV_BYPASS=%s 不會繞過：只認 true", async (bypass) => {
    expect(await status("localhost:8787", bypass)).toBe(401);
  });
});

describe("Access service token", () => {
  it("沒有 email 的 JWT 在 common_name 等於設定的 Client ID 時可以使用 API", async () => {
    expect((await withJwt({ email: null, common_name: env.ACCESS_SERVICE_CLIENT_ID })).status).toBe(200);
  });

  it("沒有 email 的 JWT 在 common_name 不是設定的 Client ID 時回 403", async () => {
    const res = await withJwt({ email: null, common_name: "someone-else.access" });
    expect(res.status).toBe(403);
    expect(await errorCode(res)).toBe("FORBIDDEN");
  });

  it("沒有 email 也沒有 common_name 的 JWT 回 403", async () => {
    expect((await withJwt({ email: null })).status).toBe(403);
  });

  it("沒有設定 ACCESS_SERVICE_CLIENT_ID 時，沒有 email 的 JWT 一律回 403", async () => {
    const unset = { ...env, ACCESS_SERVICE_CLIENT_ID: undefined };
    for (const common_name of [env.ACCESS_SERVICE_CLIENT_ID, "", undefined]) {
      const request = new Request("https://kuramai.test/api/transactions", {
        headers: { "Cf-Access-Jwt-Assertion": await token({ email: null, common_name }) },
      });
      await expect(teamVerifier(request, unset), String(common_name)).rejects.toMatchObject({ status: 403, code: "FORBIDDEN" });
    }
  });
});
