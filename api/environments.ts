const ACCESS_TEAM_DOMAIN = "rina-sakura-daisuki.cloudflareaccess.com";

export const ENVIRONMENTS = {
  kuramai: {
    url: "https://kuramai.azabu-mai.workers.dev",
    d1Id: "b46688d8-2cac-4f37-a996-2a08d1d2c225",
    accessTeamDomain: ACCESS_TEAM_DOMAIN,
  },
  "kuramai-test": {
    url: "https://kuramai-test.azabu-mai.workers.dev",
    d1Id: "c8dc0e06-a0cc-4ab7-b2bc-2c00cbd32a9f",
    accessTeamDomain: ACCESS_TEAM_DOMAIN,
  },
} as const;

export type EnvironmentName = keyof typeof ENVIRONMENTS;

export const LOCAL_D1_ID = "6b0c64a0-3f4e-4c2a-9a51-7d3e2f8b1c90";

export const PRODUCTION: EnvironmentName = "kuramai";
export const TEST: EnvironmentName = "kuramai-test";

export function isEnvironmentName(name: string): name is EnvironmentName {
  return Object.hasOwn(ENVIRONMENTS, name);
}
