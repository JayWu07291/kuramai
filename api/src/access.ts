import type { MiddlewareHandler } from "hono";
import { createRemoteJWKSet, errors, jwtVerify, type JWTVerifyGetKey } from "jose";
import type { Bindings } from "./env";
import { ApiError } from "./errors";

export type AccessVerifier = (request: Request, env: Bindings) => Promise<void>;

type AccessConfig = { issuer: string; audience: string; allowedEmails: Set<string> };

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
      if (err instanceof errors.JOSEError && !(err instanceof errors.JWKSTimeout)) {
        throw new ApiError(401, "INVALID_ACCESS_TOKEN", "登入已失效，請重新登入");
      }
      throw err;
    }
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

export function setAccessVerifier(next: AccessVerifier): AccessVerifier {
  const previous = verifier;
  verifier = next;
  return previous;
}

const LOCAL_HOSTS = new Set(["localhost", "127.0.0.1", "[::1]"]);

const devBypass = (env: Bindings, url: string) =>
  env.ACCESS_DEV_BYPASS === "true" && LOCAL_HOSTS.has(new URL(url).hostname);

export const requireAccess: MiddlewareHandler<{ Bindings: Bindings }> = async (c, next) => {
  if (!devBypass(c.env, c.req.url)) await verifier(c.req.raw, c.env);
  await next();
};
