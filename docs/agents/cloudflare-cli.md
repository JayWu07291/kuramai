# Cloudflare CLI

Which tool drives which Worker, how each one deploys, how to roll back, and what the local Cloudflare tools can do. Decisions come from #125, #146 and #148.

- **New Worker**: the thin Worker from the Go migration. It uses `cf` from day one.
- **Old Worker**: the current `ledger` Worker in `worker/`. It stays on Wrangler, together with `scripts/dev-api.ts` and `scripts/deploy-wizard.sh`, until the cutover (改版上線) deletes them. Its production secrets `ACCESS_TEAM_DOMAIN` (`<team>.cloudflareaccess.com`), `ACCESS_AUD` (the Access application's Application Audience (AUD) Tag) and `ACCESS_ALLOWED_EMAILS` are set with `wrangler secret put <name>`; without any one of them the API refuses every request. The deploy steps (D1, Access, secrets, acceptance) are all in `bash scripts/deploy-wizard.sh` (#17); a rerun reuses the values in `.deploy.vars` (git-ignored).
  - The `/wizard` skill generated it. The functions from the top through `finish` are the wizard library: do not hand-edit them.
  - It creates the D1 with `--update-config=false`: otherwise Wrangler adds a second binding, reorders `wrangler.jsonc`, and the `DB` binding still has no `id`. The script writes `database_id` into the `DB` binding itself.

## New Worker on `cf`

- It lives in `api/`, a pnpm workspace package of its own: `cf dev` looks for a dev server (Wrangler) only in the `package.json` of the current directory, so `api/` needs its own. Run its scripts from the root as `pnpm api:dev`, or inside `api/` as `pnpm dev`.
- Config is `api/cloudflare.config.ts` (`import { bindings, defineConfig } from "cf/config"`). It has no `wrangler.jsonc` or `wrangler.config.ts`, because it serves no assets. `cf` runs Wrangler underneath and writes generated types to `api/.cloudflare/` (git-ignored).
- The migrations directory is passed with `--dir` in the `package.json` scripts.
- Tests use `@cloudflare/vitest-plugin` with `experimental.newConfig` pointing at `api/cloudflare.config.ts`. `wrangler` and `experimental.newConfig` cannot be set together.
- One config file serves every environment (confirmed in #167): the default export is a function of `{ mode }`, and every `cf` command takes `--mode`. `--mode kuramai` and `--mode kuramai-test` select the two cloud environments; `development` (`cf dev` and the local D1 scripts) and `test` (Vitest's own mode) select the local D1. `cf` refuses `local` as a mode name (it clashes with `.env.local`). Any other mode, or none, makes the config throw, so a bare `cf deploy` cannot ship the local config. Every `cf` command run inside `api/` loads this config, so it needs `--mode` too, even `cf d1 list`.

### Environments

| | 正式環境 | 測試環境 |
|---|---|---|
| `--mode`, Worker, D1, Access application | `kuramai` | `kuramai-test` |
| URL | `https://kuramai.azabu-mai.workers.dev` | `https://kuramai-test.azabu-mai.workers.dev` |
| `allowed_uris` | `kuramai://oauth/callback` | `kuramai-test://oauth/callback` |
| Data | Real | Fake only (#148 decision 2) |

- `api/environments.ts` holds the D1 IDs, URLs and the Access team domain. The config, `scripts/deploy.ts` and the hook all read it.
- `ACCESS_AUD`, `ACCESS_ALLOWED_EMAILS` and, on `kuramai-test` only, `ACCESS_SERVICE_CLIENT_ID` (see "Seed data and reset") are Worker secrets, set once per Worker with `cf workers secrets bulk --worker <name> --secrets @file.json` (values `{"type":"secret_text","text":"…"}`). They survive `cf deploy`. The AUD exists only after the Access application is created, and the emails stay out of the repo.
- Access applications: type `self_hosted` with a `worker` destination (the Worker's ID from `cf workers get <name>`), the shared reusable policy 「Allow emails: 2026/10/25」, session `730h`, Managed OAuth on from creation: loopback allowed, localhost refused, `allowed_uris` holds only that environment's scheme, grant `session_duration` `336h` (the refresh token lifetime, user's choice in #167).
- Pass a JSON body to `cf` as `@path/to/file.json`. Inline JSON in `--body` arrives broken through `npx` on Windows.

### Local run

1. `pnpm api:db:reset:local` (see "Seed data and reset" below): an empty local D1 with every migration and the seed data. Run it with `pnpm api:dev` stopped. To apply a new migration and keep the local data, run `pnpm api:db:migrate:local` instead.
2. `api/.dev.vars` (git-ignored) with `ACCESS_DEV_BYPASS=true`, `ACCESS_TEAM_DOMAIN`, `ACCESS_AUD` and `ACCESS_ALLOWED_EMAILS` set to any non-empty value.
3. `pnpm api:dev`, then `curl 'http://localhost:8787/api/monthly-summary?month=<this month, YYYY-MM>'` returns the seed's cells and a `ledgerVersion` equal to the reset's commit count (the script prints it). A commit must send that version; `api-examples/commit-request.json` sends 7 and gets a 409.

### Seed data and reset

`pnpm api:db:reset:local` and `pnpm api:db:reset:test` (`scripts/reset-db.ts`, #168, #208) reset one D1 to the seed data in 4 steps: ① generate the seed commits, ② empty the D1, ③ apply `api/migrations`, ④ send each commit to `POST /api/commit`, in order. The seed takes the real write path, so the Worker's validation and monthly summary (ADR-0010) run on it. The script accepts only `local` and `kuramai-test`; it has no production target.

- **Seed**: `go run ./cmd/seed -out <file>` (package `seed/`) writes 6 months of made-up data ending today as a JSON array of commit requests: the first holds the settings and the opening balances, then one per week (days 1–7, 8–14, 15–21, 22 to month end). Each commit is assembled on a `rules.Ledger` and applied before the next. A `MissingError` is answered from its item list with `WithCurrency` / `WithAccount`; the ledger already holds every transaction sent so far, so the read adds 0 transactions. The seed covers foreign currency, an exchange, market-rate estimates, estimates still waiting for a rate (the last 3 days have no rate), transfers, merchants, an archived category (`learning`), one edit and one delete per month, and one backdated exchange that creates cascaded transactions. Reimbursements and recurring transactions are added by the issues that support them. Names are invented: no real names (ADR-0003).
- **Ledger version** after a reset equals the number of commits: 1 + 4 per full month + the weeks of this month that have started (24 on 2026-11-19).
- **Commit size**: one commit per month took 11–24 ms CPU on `kuramai-test`, over the Workers Free limit of 10 ms. One per week takes 4–8 ms (measured with `wrangler tail --format json`, field `cpuTime`; tail samples, so it showed 12 of 24 events per run).
- **Rows**: a few hundred transactions; the count depends on today's date. The tool prints the commit count and the row counts.
- **Today** is the date in Asia/Taipei, whatever the machine's time zone. `-today YYYY-MM-DD` fixes it.
- **Emptying**: locally the script deletes `api/.wrangler/state/v3/d1`; `cf dev` locks it on Windows, so stop `pnpm api:dev` first. On the test D1 (`cf d1 query --local` does not exist, so this path is cloud only) it lists the tables in `sqlite_master` and drops every one, `d1_migrations` included, with `PRAGMA defer_foreign_keys = on`. `_cf_` tables belong to D1 and stay.
- **Sending locally**: the script starts `cf dev` itself on a port outside the dev ports (`RESET_API_PORTS` in `scripts/dev-ports.ts`, from 8797), so a running `pnpm api:dev` keeps its port. It needs `ACCESS_DEV_BYPASS=true` in `api/.dev.vars` (see "Local run"). It runs `node_modules/cf/bin/cf` with Node, not through `pnpm`, and stops the whole process tree with `taskkill /T /F` at the end, so no `workerd.exe` keeps the port or the state.
- **Sending to the test Worker**: the reset posts to the deployed `kuramai-test` Worker, so **deploy first**: `pnpm deploy:test`, then `pnpm api:db:reset:test`. The script never deploys. When any commit fails, it stops at once and prints the Worker's error and the hint to deploy the current branch. A rerun starts again from emptying.
- **Credentials for the test Worker**: `api/.reset.vars` (git-ignored) holds `ACCESS_CLIENT_ID=…` and `ACCESS_CLIENT_SECRET=…` of the Access service token `kuramai-test-reset` (created 2026-11-19, expires 2027-11-19). The script sends them as `CF-Access-Client-Id` and `CF-Access-Client-Secret`. Without the file it stops before emptying and says how to create one. The token passes Access through the reusable policy 「Service Auth: kuramai-test reset」 (decision `non_identity`), attached only to the `kuramai-test` application. The JWT of a service token has no `email`; `api/src/access.ts` then requires `common_name` to equal the Worker secret `ACCESS_SERVICE_CLIENT_ID` (the Client ID), set only on `kuramai-test`. On `kuramai` the secret is unset, so the Worker answers 403 even if Access let the token through.
- **New token** (expired or lost): ask the user first (an Access change). `cf zero-trust access service-tokens create --body @file.json` (`{"name":"kuramai-test-reset","duration":"8760h"}`) prints the Client Secret once: write it straight into `api/.reset.vars`, never into the conversation. Put the new token ID in the policy's `include` (`cf zero-trust access policies update`), and set `ACCESS_SERVICE_CLIENT_ID` on `kuramai-test` with `cf workers secrets bulk`. `cf zero-trust access applications update` is a PUT: send the whole application, read from `applications list`, or it resets the other settings.
- **Test D1**: `pnpm api:db:reset:test` needs no question to the user (#148 decision 2: the test D1 holds fake data only). Tell the user first, as with `pnpm deploy:test`: the reset drops whatever the last branch wrote.

**After abandoning a branch** that applied a migration to the test D1 with `pnpm deploy:test`:

1. `git switch main && git pull --prune`.
2. `pnpm deploy:test`: the test Worker runs `main`'s code again.
3. `pnpm api:db:reset:test`: the test D1 gets `main`'s migrations and the seed. The abandoned migration's tables are dropped with the rest.
4. `curl` a read endpoint of the test Worker, or open the 「測試」 app, and check that it returns the seed.

Facts behind these steps (checked 2026-11-11, `cf` 1.0.0-beta.28):

- `cf d1 migrations apply` takes only a D1 ID in UUID v4 (or 32-hex) form; names and binding names are refused. Locally the ID must match the local `DB` binding's `id` in `cloudflare.config.ts`, a fixed placeholder UUID; the cloud IDs are in `api/environments.ts`.
- `cf d1 migrations apply --local` writes by default to `cf`'s own global state directory, but `cf dev` (Wrangler) reads `api/.wrangler/state`. The scripts pass `--persist-to .wrangler/state` so both use the same database. `cf dev` itself runs without `--persist-to`.
- `cf d1 query --local` has no local equivalent ("The local explorer API does not implement POST /d1/database/…/query"). Write local data through a migrations directory instead.
- `workerd.exe` runs on this machine (Smart App Control is off).
- On Windows, stopping `cf dev` (with `timeout`, or by stopping the agent's background task) stops only `pnpm`: the `cf`, `cf-wrangler.js` and `workerd.exe` processes keep running. The port stays taken, the next start moves to 8788, and `api/.wrangler/state` stays locked. Find them with `Get-CimInstance Win32_Process` (command line contains `cf\bin\cf" dev`) and ask the user before killing the tree. A clean way to stop it: run `pnpm api:dev` in a terminal that can receive keystrokes, and send `x` to end it; the port is free afterwards (#167).
- `cf` is pinned to an exact version in `package.json`; Dependabot opens the upgrade PRs. Its upgrades often bring a new `workerd`, which must be added to `allowBuilds` in `pnpm-workspace.yaml` (ADR-0021).
- `api/` is its own pnpm workspace package: `cf dev` looks for the dev server only in the current directory's `package.json`.
- Node: local machines run Node 26. `engines` sets only the floor `>=24.22.0`, so Workers Builds' default Node 24 still works. Raise the floor before 2028-04, or when Workers Builds changes its default.

### Still on Wrangler

Both are gaps found in the `cf` and Wrangler command comparison (#116).

| Item | Why | Recheck on each `cf` upgrade |
|---|---|---|
| Wrangler bundler | The bundler the new Worker uses needs Wrangler in the project, so `wrangler` stays in devDependencies | Can `cf` bundle the new Worker without Wrangler? |
| `wrangler tail` | `cf` has no `tail` | Does `cf` stream a deployed Worker's logs? |

#125 listed a third, conditional item: Workers Builds deploying with `cf build` + `cf deploy --prebuilt`, falling back to Wrangler on failure. #146 decision 6 replaced it with the manual `pnpm deploy:prod` below.

`cf dev` lacks `--inspector-port` and `--persist-to`; the new Worker's dev scripts do not use them, so they are not a reason to keep Wrangler.

### Using `cf`

- Find a command with `cf cli search "<what you want to do>"` (its own advice) rather than walking `--help` level by level.
- `cf d1 list` names the ID field `uuid`, and its `num_tables` is always `0`. For a database's real table count use `cf d1 get <ID>`. `cf d1 info` does not exist.
- `cf d1 migrations list` and `cf d1 migrations apply` work against the remote database after `cf auth login`, with no 7403 error (#167 applied 3 migrations to `kuramai-test`). The 7403 belongs to Wrangler's OAuth token, which has no D1 permission. Outside a terminal, `apply` answers its own confirmation prompt with yes.
- **API errors.** `cf` prints an API error to stderr as an `APIError` box with the code in brackets (`[10007] This Worker does not exist on your account.`).
  - On `cf` 1.0.0-beta.28 every API error tried exited 1 (2026-11-21, #251): `workers deployments list` (unknown Worker, bad token), `d1 time-travel get-bookmark` and `d1 query` (unknown D1, SQL error), `d1 migrations apply` (unknown D1) and `deploy` (bad token, via `CLOUDFLARE_API_TOKEN`).
  - A step that reads `cf`'s JSON goes through `cfJson` in `scripts/run.ts`, the one place that parses it. It also reads stderr and the JSON itself, because this doc once said `cf` could exit 0 on an API error (not reproduced in #251). A caller can allow API error codes: `deploy.ts` allows `10007`, a Worker never deployed.
  - The steps that print no JSON (`migrations apply`, `deploy`) go through `cf` in `scripts/run.ts` and check only the exit code. After a `cf` upgrade, recheck them with a bad `CLOUDFLARE_API_TOKEN`: the token fails before anything is written.
- `cf d1 query` prints `[{ results, success, meta }]`, one entry per statement (checked against `kuramai-test` on 2026-11-12).
- An API token cannot be limited to one D1 database: `D1 Read`, `D1 Write` and `D1 Metadata Read` have only the account scope (`cf user tokens permission-groups list`). Protection between the two databases rests on the hook below.

## Deploying

### Old `ledger` Worker

- It is disconnected from Workers Builds (the Git connection is cut in the dashboard, #170). Merging to `main` builds and deploys nothing.
- To ship a change, ask the user, then deploy by hand from a clean, up-to-date `main`: `git switch main && git pull --prune`, `git status` clean, then `pnpm exec wrangler deploy` (its `build.command` builds `web/dist` first). Any other checkout ships whatever it holds: on 2026-10-26 a deploy from `fix/109` put unreviewed changes in production.
- Local Wrangler cannot apply remote D1 migrations: `wrangler d1 migrations apply --remote` returns 7403 (the Wrangler OAuth token has no D1 permission). A new migration for the old Worker needs the user's own environment.
- `wrangler.jsonc` has exactly one D1 binding, `DB`, with its `database_id` (`test/wrangler-config.test.ts`). When `wrangler d1 create` offers to edit the config, answer no: a yes adds a second, remote binding (#17). Without an ID the deploy reuses the last binding, and the remote binding sends local tests to the production database, where Access blocks them.
- After deploying a change to sign-in, the service worker, or the API client, run the checks in `production-checks.md`.

### New Worker

`scripts/deploy.ts` deploys one environment in 4 steps: ① record the current Worker version ID, ② record the D1 Time Travel bookmark, ③ apply the D1 migrations, ④ `cf deploy`. It ends by printing the rollback commands with the recorded values; copy them into the PR or the report.

- **Test**: `pnpm deploy:test`, no need to ask. First tell the user which branch you deploy: there is one test environment, and the last deploy wins, so parallel worktrees overwrite each other.
- **Production**: ask the user, then `pnpm deploy:prod` from `main`. The script refuses unless the checkout is on `main`, clean, and equal to `origin/main`.
- **Migration order** (#148 decision 5): ① `pnpm deploy:test` applies the migration to the test D1. ② Check the test environment with `curl` or the 「測試」 app. ③ Merge the PR. ④ Ask the user, then `pnpm deploy:prod`. Merging alone deploys nothing, so the production migration always runs before the production code. If the branch is abandoned, follow "After abandoning a branch" in "Seed data and reset".
- **API version** (#243): the APPs send `Kuramai-Api-Version: <syncer.APIVersion>` on every Worker request. Below `MIN_API_VERSION` (`api/src/api-version.ts`) the Worker answers 426 with `UPDATE_REQUIRED` (`api-examples/update-required-426.json`); a request without the header is handled as usual (seed, `curl`, tests). The sync package then stops sending and keeps the queue, and the screen state sets `App.UpdateRequired`.
  - Change the Worker by adding only: a new field or endpoint keeps every APP working, and needs no version change.
  - When the Worker must break the format: ① raise `syncer.APIVersion` and make the APP speak both formats, ② publish the APPs (「正式」 tag, `docs/agents/workflow.md`) and wait until the user has updated each device, ③ then raise `MIN_API_VERSION` and deploy the Worker. Deploying the Worker first breaks every APP not yet updated, and the queue on those devices waits until they update.
- Workers Builds: neither new Worker is connected to Git; `cf deploy` creates a Worker without a Builds connection. To use Builds as a fallback for a failing `cf` deploy, connect it in the dashboard with the deploy command `npx wrangler versions upload`: builds then upload versions without deploying them (Workers Builds docs, "Disconnecting builds"). The docs describe no manual trigger. Seen on the old Worker when it used Builds: its check run carries no build log, and the builds API answers 403 to the local OAuth token, so ask the user to paste the log from the dashboard.

### Hook

`.claude/hooks/cloudflare-guard.ts` is a `PreToolUse` hook on Bash, PowerShell and the Cloudflare MCP `execute` (#148 decision 11). Its tests are `.claude/hooks/cloudflare-guard.test.ts`.

- A `cf` or `wrangler` command that deploys, uploads or switches versions, touches a secret, restores, deletes, or writes a remote D1 (`--remote`, `migrations apply`, `execute`, `query`, `raw` without `--local`), or changes a D1 database (`d1 create`, `edit`, `undelete`) passes only when it is a `cf` command that names the test environment (`kuramai-test` or the test D1 ID), no production name, and no other D1 ID. Wrangler commands of this kind always ask: the test environment uses `cf` only, and `--env` falls back to the production `ledger` config. A chain passes only when every part passes; a test command chained with anything else goes to the normal permission rules. Everything else of that kind returns `"ask"`, including a command that names no environment. `--dry-run` and read-only commands go to the normal permission rules.
- A `cf zero-trust` command always asks, unless its first known verb after `zero-trust` is `list` or `get`, or it has `--help` or `-h` (#208): Access applications, policies and service tokens live in the account both environments share, and a name in the command does not show which sign-in it changes.
- `pnpm deploy:test` and `pnpm api:db:reset:test` pass; `pnpm deploy:prod` and the MCP `execute` always return `"ask"`. `scripts/deploy.ts` and `scripts/reset-db.ts` count when they are the command itself (`./scripts/deploy.ts`) or a runner (`node`, `tsx`, `bun`, `deno`, `ts-node`, `vite-node`) comes before them: `cat`, `grep` or `git show` on them go to the normal permission rules. `reset-db.ts` passes with `kuramai-test`, goes to the normal permission rules with `local`, and asks otherwise.
- In auto mode an `"ask"` still shows the permission prompt with the hook's reason (checked by the user in #167).
- The hook reads only command text. It splits chained commands and subshells, joins `\` line continuations, judges every quoted string that contains a space as a command of its own (so `bash -lc "…"`, `pwsh -Command "…"` and `kero send <pane> "…"` are covered, and a quoted `cf deploy` in a `grep` also asks), and matches D1 IDs in any case, with or without dashes. It skips text that names Cloudflare commands without running them: the body of a heredoc with a quoted delimiter (`<<'EOF'`, so the shell expands nothing in it) that `cat > f`, `cat >> f`, `git commit -F -` or `gh … --body-file -` reads, and the quoted values of `--message`, `--title`, `--body`, `--notes`, and `-m` inside `git commit` (`-m` is `--mode` for `cf`). It still judges all heredoc bodies when the command also has a shell, `eval`, `source`, `xargs` or an interpreter (`node`, `python`, `tsx`, `bun`, `deno`), because the written file may then run; and a message value that holds `$(` or a backtick, because the shell runs it. It misses `curl` to the Cloudflare API, and a command wrapped in another script or alias. For those, the rule is the same: anything that changes production waits for the user.
- Claude Code reads hooks when a session starts. A change to the hook script applies at once; a change to its entry in `.claude/settings.json` needs a new session or a review in `/hooks`.

## R2

One public bucket holds the apps' builds (#144, created 2026-11-20 in #232). Windows uses other paths in the same bucket later.

| | Value |
|---|---|
| Bucket | `kuramai-apps`, location hint `apac` |
| Public URL | `https://pub-8ba43eb309f84ae8b75adc02b8998272.r2.dev` (the bucket's r2.dev domain; rate-limited, enough for one user) |
| SideStore source | `ios/source.json`: one source, one entry per app, newest build only |
| 「測試」 | `ios/test/kuramai-test-<version>-<build>.ipa`, `ios/test/icon.png` |
| 「正式」 | `ios/prod/kuramai-<version>-<build>.ipa`, `ios/prod/icon.png` |

- **Upload**: only `.github/workflows/ios.yml`. It PUTs through R2's S3 API (`https://<account id>.r2.cloudflarestorage.com/kuramai-apps/<key>`) with `curl --aws-sigv4`, so the runner needs no extra tool. Then it reads `ios/source.json` through the same S3 API (not the public URL, whose cache could drop the other app's entry), replaces its own app's entry with `jq`, and uploads it with `Cache-Control: no-cache`. The workflow's concurrency group `ios-publish` keeps 2 builds from rewriting the source at once.
- **Credentials**: GitHub secrets `R2_ACCESS_KEY_ID` and `R2_SECRET_ACCESS_KEY`, from an R2 account API token with "Object Read & Write" on `kuramai-apps` only (named `kuramai-apps-ci-upload`). The account ID is the repo variable `CLOUDFLARE_ACCOUNT_ID`. The local `cf auth login` token cannot create API tokens (403 on `cf accounts tokens create` and `cf user tokens create`), so the user creates a new one in the dashboard (R2 → Manage API tokens), then sets both secrets with `gh secret set`. Ask the user first: it is a change outside the repo.
- **Reading**: `curl` the public URL. `cf r2 objects` works with the local login for anything else; deleting an object is a change outside the repo, so ask first.
- Old `.ipa` files stay: they are the rollback path (see "Rollback").

## Rollback

Three layers, from cheapest to last resort.

1. **Worker code.** `scripts/deploy.ts` records the current version ID. On a bad deploy, switch back to it directly: `cf workers deployments create --worker <name> --strategy percentage --versions '[{"version_id":"<ID>","percentage":100}]'` (tried on `kuramai-test` in #167; `--strategy` is required). A secret change also creates a version, so the recorded ID can be that one.
2. **D1.** `scripts/deploy.ts` records the Time Travel bookmark before the migration. If data breaks, restore with `cf d1 time-travel restore <D1 ID> --bookmark <bookmark>`. A restore drops every write after the bookmark, so ask the user before restoring. On the Free plan Time Travel reaches back 7 days (30 on Workers Paid; D1 docs, Time Travel).
   - Migrations are additive only: new tables, new columns. A migration that drops or renames goes in its own later PR, after the code that stops using the old shape is deployed. Then the previous code always runs on the new schema, and layer 1 always works.
3. **App.** Windows "正式": reinstall the previous tag's build from R2. iPhone: the source lists only the newest build, but every `.ipa` stays in R2 under its build number (see "R2"). Open the previous one's URL in the browser and share it to SideStore.

## Local tools

Installed at user level on the user's Windows machine only. Other machines and cloud agents have none of them.

| Tool | Detail |
|---|---|
| Claude Code plugin | `cloudflare@cloudflare`, from `cloudflare/skills`. Install: `claude plugin marketplace add cloudflare/skills`, `claude plugin install cloudflare@cloudflare`. |
| Skills | Relevant here: `cf-cli`, `wrangler`, `workers-development`, `workers-best-practices`, `workers-profiling`, `cloudflare`. |
| MCP server | `cloudflare`, `https://mcp.cloudflare.com/mcp` (streamable-http). |
| Global `cf` | `npm install -g cf --allow-scripts=workerd`. The project's own `cf` is the pinned one. |
| Sign-in | `cf auth login` (OAuth), account `JayWu07291`. The token covers nearly every permission. |

Prefer these over clicking through the dashboard in a browser.

- The plugin is third-party and does not auto-update. Turn auto-update on for the `cloudflare` marketplace in `/plugin`, or update by hand.
- Windows Smart App Control (智慧型應用程式控制) blocks unsigned binaries: the global `cf`'s `workerd` `1.20261104.1` fails with `應用程式控制原則已封鎖此檔案。` while the project's `workerd` `2026-10-19` runs. The cause is unconfirmed, probably a new build without reputation yet. After Dependabot bumps the project's `workerd`, `cf dev` and the Worker tests can hit the same block.
