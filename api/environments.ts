import { existsSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";

export const ENVIRONMENT_NAMES = ["kuramai", "kuramai-test"] as const;

export type EnvironmentName = (typeof ENVIRONMENT_NAMES)[number];

export type EnvironmentConfig = {
  url: string;
  d1Id: string;
  accessTeamDomain: string;
};

export type Environments = Record<EnvironmentName, EnvironmentConfig>;

export const LOCAL_D1_ID = "6b0c64a0-3f4e-4c2a-9a51-7d3e2f8b1c90";
export const PRODUCTION: EnvironmentName = "kuramai";
export const TEST: EnvironmentName = "kuramai-test";
export const LOCAL_ENVIRONMENTS_FILE = fileURLToPath(new URL("./.environments.local.json", import.meta.url));

export function isEnvironmentName(name: string): name is EnvironmentName {
  return (ENVIRONMENT_NAMES as readonly string[]).includes(name);
}

type RawEnv = { url?: unknown; d1Id?: unknown };
type RawFile = { accessTeamDomain?: unknown; kuramai?: RawEnv; "kuramai-test"?: RawEnv };

function requireString(value: unknown, field: string, filePath: string): string {
  if (typeof value !== "string" || value.trim() === "") {
    throw new Error(`${filePath} 缺少有效的 ${field}`);
  }
  return value.trim();
}

export function loadEnvironments(filePath: string = LOCAL_ENVIRONMENTS_FILE): Environments {
  if (!existsSync(filePath)) {
    throw new Error(
      `找不到 ${filePath}。請複製 api/environments.example.json 成 api/.environments.local.json（git 不追蹤），並填入實際的 Access team domain、Worker 網址和 D1 ID。`,
    );
  }
  const raw = JSON.parse(readFileSync(filePath, "utf8")) as RawFile;
  const accessTeamDomain = requireString(raw.accessTeamDomain, "accessTeamDomain", filePath);
  return {
    kuramai: {
      url: requireString(raw.kuramai?.url, "kuramai.url", filePath),
      d1Id: requireString(raw.kuramai?.d1Id, "kuramai.d1Id", filePath),
      accessTeamDomain,
    },
    "kuramai-test": {
      url: requireString(raw["kuramai-test"]?.url, "kuramai-test.url", filePath),
      d1Id: requireString(raw["kuramai-test"]?.d1Id, "kuramai-test.d1Id", filePath),
      accessTeamDomain,
    },
  };
}

export function loadEnvironment(name: EnvironmentName, filePath: string = LOCAL_ENVIRONMENTS_FILE): EnvironmentConfig {
  return loadEnvironments(filePath)[name];
}

export function tryLoadEnvironments(filePath: string = LOCAL_ENVIRONMENTS_FILE): Environments | undefined {
  if (!existsSync(filePath)) return undefined;
  try {
    return loadEnvironments(filePath);
  } catch {
    return undefined;
  }
}
