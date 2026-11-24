import type { MiddlewareHandler } from "hono";
import { ApiError, validationError } from "./errors";

export const API_VERSION_HEADER = "Kuramai-Api-Version";

// Raise only when the Worker breaks the format, after the APPs that send the new version are out (docs/agents/cloudflare-cli.md).
export const MIN_API_VERSION = 1;

export const requireApiVersion: MiddlewareHandler = async (c, next) => {
  const sent = c.req.header(API_VERSION_HEADER);
  if (sent !== undefined) {
    if (!/^\d{1,9}$/.test(sent)) throw validationError(`${API_VERSION_HEADER} 必須是整數`);
    if (Number(sent) < MIN_API_VERSION) throw new ApiError(426, "UPDATE_REQUIRED", "APP 版本太舊，請更新 APP");
  }
  await next();
};
