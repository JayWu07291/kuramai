import { env } from "cloudflare:test";
import { createLocalJWKSet, exportJWK, generateKeyPair, SignJWT, type CryptoKey } from "jose";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { type AccessVerifier, jwtVerifier, setAccessVerifier } from "../src/access";
import { api, errorCode } from "./helpers";

// 這個檔案測真的 JWT 驗證，只把 Access 團隊的公鑰換成本機產生的一組。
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

/** email 是 null 時 JWT 沒有 email：service token 的 JWT 只有 common_name（Client ID）。 */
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
});

// 重設測試環境的指令用 service token 送出種子資料（#208）。service token 的 JWT 沒有 email，只有 common_name（Client ID）。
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
    // 只有 kuramai-test 設這個秘密資料：正式環境沒有它，service token 一律不能用。
    const unset = { ...env, ACCESS_SERVICE_CLIENT_ID: undefined };
    for (const common_name of [env.ACCESS_SERVICE_CLIENT_ID, "", undefined]) {
      const request = new Request("https://kuramai.test/api/transactions", {
        headers: { "Cf-Access-Jwt-Assertion": await token({ email: null, common_name }) },
      });
      await expect(teamVerifier(request, unset), String(common_name)).rejects.toMatchObject({ status: 403, code: "FORBIDDEN" });
    }
  });
});
