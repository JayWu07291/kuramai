import type { MiddlewareHandler } from "hono";
import { createRemoteJWKSet, errors, jwtVerify, type JWTVerifyGetKey } from "jose";
import type { Bindings } from "./env";
import { ApiError } from "./errors";

/** 驗證一個請求有通過 Cloudflare Access；不通過就丟出 ApiError（401 或 403）。 */
export type AccessVerifier = (request: Request, env: Bindings) => Promise<void>;

type AccessConfig = { issuer: string; audience: string; allowedEmails: Set<string> };

/** 設定缺任何一項就拒絕所有請求：部署時忘了設定，不能變成誰都能用。 */
function accessConfig(env: Bindings): AccessConfig {
  const teamDomain = env.ACCESS_TEAM_DOMAIN?.trim().replace(/^https:\/\//, "").replace(/\/+$/, "");
  const audience = env.ACCESS_AUD?.trim();
  const allowedEmails = new Set(
    (env.ACCESS_ALLOWED_EMAILS ?? "").split(",").map((e) => e.trim().toLowerCase()).filter(Boolean),
  );
  if (!teamDomain || !audience || allowedEmails.size === 0) {
    throw new ApiError(500, "ACCESS_NOT_CONFIGURED", "伺服器還沒設定 Cloudflare Access");
  }
  return { issuer: `https://${teamDomain}`, audience, allowedEmails };
}

/**
 * 用 Access 團隊的公鑰驗證 `Cf-Access-Jwt-Assertion`：簽章、issuer、audience、期限，再比對 email 白名單。
 * `keysFor` 收到 issuer（`https://<團隊網域>`），回傳公鑰；測試時換成本機產生的公鑰。
 */
export function jwtVerifier(keysFor: (issuer: string) => JWTVerifyGetKey): AccessVerifier {
  return async (request, env) => {
    const config = accessConfig(env);
    const token = request.headers.get("Cf-Access-Jwt-Assertion");
    if (!token) throw new ApiError(401, "UNAUTHENTICATED", "請先登入");
    let email: unknown;
    let commonName: unknown;
    try {
      const { payload } = await jwtVerify(token, keysFor(config.issuer), {
        issuer: config.issuer,
        audience: config.audience,
        algorithms: ["RS256"],
      });
      email = payload.email;
      commonName = payload.common_name;
    } catch (err) {
      // 抓不到公鑰之類的錯誤不是使用者的問題，交給 onError 回 500。
      if (err instanceof errors.JOSEError && !(err instanceof errors.JWKSTimeout)) {
        throw new ApiError(401, "INVALID_ACCESS_TOKEN", "登入已失效，請重新登入");
      }
      throw err;
    }
    // service token 的 JWT 沒有 email，common_name 是它的 Client ID（#208）。只有設定了 ACCESS_SERVICE_CLIENT_ID 的環境
    // （kuramai-test）收這條路徑：重設指令用它送出種子資料。
    if (email === undefined) {
      const clientId = env.ACCESS_SERVICE_CLIENT_ID?.trim();
      if (!clientId || commonName !== clientId) throw new ApiError(403, "FORBIDDEN", "這個帳號不能使用");
      return;
    }
    if (typeof email !== "string" || !config.allowedEmails.has(email.toLowerCase())) {
      throw new ApiError(403, "FORBIDDEN", "這個帳號不能使用");
    }
  };
}

// 每個團隊網域共用一份公鑰快取，jose 會在 kid 對不上（Access 換鑰匙）時重抓。
const remoteKeys = new Map<string, JWTVerifyGetKey>();
const accessCerts = (issuer: string) => {
  let keys = remoteKeys.get(issuer);
  if (!keys) {
    keys = createRemoteJWKSet(new URL(`${issuer}/cdn-cgi/access/certs`));
    remoteKeys.set(issuer, keys);
  }
  return keys;
};

let verifier: AccessVerifier = jwtVerifier(accessCerts);

/** 換掉 Access 驗證器，回傳原本的那個。只有測試用。 */
export function setAccessVerifier(next: AccessVerifier): AccessVerifier {
  const previous = verifier;
  verifier = next;
  return previous;
}

const LOCAL_HOSTS = new Set(["localhost", "127.0.0.1", "[::1]"]);

/**
 * 本機開發（`cf dev`）的繞過：要同時在 `.dev.vars` 設 `ACCESS_DEV_BYPASS=true`，而且請求是送到 localhost。
 * `.dev.vars` 不會跟著部署；就算正式環境誤設了這個變數，送到 workers.dev 的請求也不是 localhost。
 */
const devBypass = (env: Bindings, url: string) =>
  env.ACCESS_DEV_BYPASS === "true" && LOCAL_HOSTS.has(new URL(url).hostname);

export const requireAccess: MiddlewareHandler<{ Bindings: Bindings }> = async (c, next) => {
  if (!devBypass(c.env, c.req.url)) await verifier(c.req.raw, c.env);
  await next();
};
