const ACCESS_TEAM_DOMAIN = "team.cloudflareaccess.com";

export const ENVIRONMENTS = {
  kuramai: {
    url: "https://kuramai.example.workers.dev",
    d1Id: "00000000-0000-4000-8000-000000000001",
    accessTeamDomain: ACCESS_TEAM_DOMAIN,
  },
  "kuramai-test": {
    url: "https://kuramai-test.example.workers.dev",
    d1Id: "00000000-0000-4000-8000-000000000002",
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
