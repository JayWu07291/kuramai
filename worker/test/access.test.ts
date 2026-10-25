import { env } from "cloudflare:test";
import { createLocalJWKSet, exportJWK, generateKeyPair, SignJWT, type CryptoKey } from "jose";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { type AccessVerifier, jwtVerifier, setAccessVerifier } from "../src/access";
import app from "../src/index";
import { api, errorCode } from "./helpers";

// 這個檔案測真的 JWT 驗證，只把 Access 團隊的公鑰換成本機產生的一組。
const TEAM = `https://${env.ACCESS_TEAM_DOMAIN}`;
let signingKey: CryptoKey;
let strangerKey: CryptoKey;
let restore: AccessVerifier;

beforeAll(async () => {
  const pair = await generateKeyPair("RS256");
  signingKey = pair.privateKey;
  strangerKey = (await generateKeyPair("RS256")).privateKey;
  const jwk = { ...(await exportJWK(pair.publicKey)), kid: "team-key", alg: "RS256" };
  restore = setAccessVerifier(jwtVerifier(() => createLocalJWKSet({ keys: [jwk] })));
});
afterAll(() => setAccessVerifier(restore));

type Claims = { email?: string; aud?: string; iss?: string; exp?: number | string };

function token(claims: Claims = {}, key: CryptoKey = signingKey) {
  const { email = "me@example.com", aud = env.ACCESS_AUD!, iss = TEAM, exp = "1h" } = claims;
  return new SignJWT({ email })
    .setProtectedHeader({ alg: "RS256", kid: "team-key" })
    .setAudience(aud)
    .setIssuer(iss)
    .setIssuedAt()
    .setExpirationTime(exp)
    .sign(key);
}

const withJwt = async (claims?: Claims, key?: CryptoKey) =>
  api("/bootstrap", { headers: { "Cf-Access-Jwt-Assertion": await token(claims, key) } });

describe("Access 登入驗證", () => {
  it("合法的 JWT 可以使用 API", async () => {
    const res = await withJwt();
    expect(res.status).toBe(200);
  });

  it("白名單的 email 不分大小寫", async () => {
    expect((await withJwt({ email: "Me@Example.com" })).status).toBe(200);
  });

  it("沒有 JWT 回傳 401", async () => {
    const res = await api("/bootstrap");
    expect(res.status).toBe(401);
    expect(await errorCode(res)).toBe("UNAUTHENTICATED");
  });

  it("找不到的 API 也要先登入", async () => {
    expect((await api("/nope")).status).toBe(401);
  });

  it("不是團隊公鑰簽的 JWT 回傳 401", async () => {
    const res = await withJwt({}, strangerKey);
    expect(res.status).toBe(401);
    expect(await errorCode(res)).toBe("INVALID_ACCESS_TOKEN");
  });

  it("不是 JWT 的字串回傳 401", async () => {
    const res = await api("/bootstrap", { headers: { "Cf-Access-Jwt-Assertion": "not-a-jwt" } });
    expect(res.status).toBe(401);
  });

  it("audience 不符回傳 401", async () => {
    expect((await withJwt({ aud: "another-app" })).status).toBe(401);
  });

  it("別的 Access 團隊發的 JWT 回傳 401", async () => {
    expect((await withJwt({ iss: "https://someone-else.cloudflareaccess.com" })).status).toBe(401);
  });

  it("過期的 JWT 回傳 401", async () => {
    expect((await withJwt({ exp: Math.floor(Date.now() / 1000) - 60 })).status).toBe(401);
  });

  it("email 不在白名單回傳 403", async () => {
    const res = await withJwt({ email: "stranger@example.com" });
    expect(res.status).toBe(403);
    expect(await errorCode(res)).toBe("FORBIDDEN");
  });

  it("沒有設定 Access 時一律拒絕", async () => {
    const res = await app.request(
      "https://ledger.test/api/bootstrap",
      { headers: { "Cf-Access-Jwt-Assertion": await token() } },
      { ...env, ACCESS_AUD: undefined },
    );
    expect(res.status).toBe(500);
    expect(await errorCode(res)).toBe("ACCESS_NOT_CONFIGURED");
  });
});

describe("開發模式繞過", () => {
  const devEnv = { ...env, ACCESS_DEV_BYPASS: "true" };

  it("本機加上 ACCESS_DEV_BYPASS 不用 JWT", async () => {
    for (const host of ["localhost:8787", "127.0.0.1:8787", "[::1]:8787"]) {
      const res = await app.request(`http://${host}/api/bootstrap`, {}, devEnv);
      expect(res.status, host).toBe(200);
    }
  });

  it("不是本機的網址不會繞過", async () => {
    const res = await app.request("https://ledger.example.workers.dev/api/bootstrap", {}, devEnv);
    expect(res.status).toBe(401);
  });

  it("本機但沒有設定 ACCESS_DEV_BYPASS 不會繞過", async () => {
    const res = await app.request("http://localhost:8787/api/bootstrap", {}, { ...env, ACCESS_DEV_BYPASS: undefined });
    expect(res.status).toBe(401);
  });

  it("ACCESS_DEV_BYPASS 只認 true", async () => {
    const res = await app.request("http://localhost:8787/api/bootstrap", {}, { ...env, ACCESS_DEV_BYPASS: "1" });
    expect(res.status).toBe(401);
  });
});
