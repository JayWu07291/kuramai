# Cloudflare

This project's Cloudflare resources and the rules for changing them. General `cf` and Wrangler usage is in the `cf-cli` and `wrangler` skills and the Cloudflare MCP `docs` tool: read them before a `cf` command you have not run in this repo. The guard hook is in `guard-hook.md`.

## The Worker

- `api/` is a pnpm workspace package of its own, because `cf dev` looks for its dev server only in the current directory's `package.json`. Run its scripts from the root as `pnpm api:dev`, or inside `api/` as `pnpm dev`.
- Config: `api/cloudflare.config.ts`, a function of `{ mode }`. `api/environments.ts` holds the D1 IDs, URLs and the Access team domain; the config, `scripts/deploy.ts` and the guard hook read it.
- **`--mode`**: every `cf` command run inside `api/` loads the config, so each one needs `--mode`, even `cf d1 list`. `kuramai` and `kuramai-test` select the cloud environments; `development` (`cf dev`, the local D1 scripts) and `test` (Vitest) select the local D1. Any other mode, or none, makes the config throw, so a bare `cf deploy` cannot ship the local config. `cf` refuses `local` as a mode name.
- Pass a JSON body to `cf` as `@path/to/file.json`: inline JSON in `--body` arrives broken through `npx` on Windows.

### Environments

| | 正式環境 | 測試環境 |
|---|---|---|
| `--mode`, Worker, D1, Access application | `kuramai` | `kuramai-test` |
| URL | `https://kuramai.azabu-mai.workers.dev` | `https://kuramai-test.azabu-mai.workers.dev` |
| `allowed_uris` | `kuramai://oauth/callback` | `kuramai-test://oauth/callback` |
| Data | Real | Fake only (#148 decision 2) |

- **Worker secrets**: `ACCESS_AUD`, `ACCESS_ALLOWED_EMAILS`, and on `kuramai-test` only `ACCESS_SERVICE_CLIENT_ID`. They survive `cf deploy`. The emails stay out of the repo.
- **Access applications**: type `self_hosted` with a `worker` destination, the shared reusable policy 「Allow emails: 2026/10/25」, session `730h`, Managed OAuth on: loopback allowed, localhost refused, `allowed_uris` holds only that environment's scheme, grant `session_duration` `336h`.
- `cf zero-trust access applications update` is a PUT: send the whole application, read from `applications list`, or it resets the other settings.

## Local run

1. `pnpm api:db:reset:local` with `pnpm api:dev` stopped: an empty local D1 with every migration and the seed. To apply a new migration and keep the local data, run `pnpm api:db:migrate:local`.
2. `api/.dev.vars` (git-ignored) with `ACCESS_DEV_BYPASS=true`, and `ACCESS_TEAM_DOMAIN`, `ACCESS_AUD` and `ACCESS_ALLOWED_EMAILS` set to any non-empty value.
3. `pnpm api:dev`, then `curl 'http://localhost:8787/api/monthly-summary?month=<YYYY-MM>'` returns the seed's cells and a `ledgerVersion` equal to the commit count the reset printed.

- On Windows, stopping `cf dev` with a timeout or by ending the agent's background task stops only `pnpm`: `cf`, `cf-wrangler.js` and `workerd.exe` keep the port and lock `api/.wrangler/state`. Run `pnpm api:dev` in a terminal that takes keystrokes and send `x` to end it. To find leftovers, look for command lines containing `cf\bin\cf" dev` (`Get-CimInstance Win32_Process`), and ask the user before killing the tree.
- Windows Smart App Control blocks unsigned binaries (`應用程式控制原則已封鎖此檔案。`). A new `workerd` from a `cf` upgrade can hit it in `cf dev` and the Worker tests.

## Seed data and reset

`pnpm api:db:reset:local` and `pnpm api:db:reset:test` (`scripts/reset-db.ts`) empty one D1, apply `api/migrations`, and send the seed (`go run ./cmd/seed`) through `POST /api/commit`, so the Worker's validation runs on it. The script has no production target.

- The seed sends one commit per week, not per month: a month's commit went over the Workers Free CPU limit of 10 ms.

- **Local**: stop `pnpm api:dev` first (`cf dev` locks the state on Windows). It needs `ACCESS_DEV_BYPASS=true` in `api/.dev.vars`.
- **Test**: the reset posts to the deployed `kuramai-test` Worker, so run `pnpm deploy:test` first; the script never deploys. It needs no question to the user (fake data only), but tell the user first: it drops whatever the last branch wrote.
- **Credentials** for the test Worker: `api/.reset.vars` (git-ignored) holds `ACCESS_CLIENT_ID` and `ACCESS_CLIENT_SECRET` of the Access service token `kuramai-test-reset` (expires 2027-11-19). It passes Access through the policy 「Service Auth: kuramai-test reset」, attached only to `kuramai-test`. The Worker accepts it only when `common_name` equals the secret `ACCESS_SERVICE_CLIENT_ID`, unset on `kuramai`.
- **New token** (expired or lost): ask the user first (an Access change). Create it with `{"name":"kuramai-test-reset","duration":"8760h"}`, write the Client Secret straight into `api/.reset.vars`, never into the conversation, put the token ID in the policy's `include`, and set `ACCESS_SERVICE_CLIENT_ID` on `kuramai-test`.
- Reset the test D1 when the shape of a transaction's `input` changed since the last reset: an old seed breaks edits on the device.

## Deploying

`scripts/deploy.ts` records the current Worker version ID and the D1 Time Travel bookmark, applies the migrations, then deploys. It prints the rollback commands with the recorded values: copy them into the PR or the report.

- **Test**: `pnpm deploy:test`, no need to ask. First tell the user which branch you deploy: there is one test environment and the last deploy wins.
- **Production**: ask the user, then `pnpm deploy:prod` from `main`. The script refuses unless the checkout is on `main`, clean, and equal to `origin/main`.
- **Sign-in**: after deploying a change to sign-in, run `production-checks.md`.
- **Migration order** (#148 decision 5): ① `pnpm deploy:test`, ② check the test environment with `curl` or the 「測試」 app, ③ merge the PR, ④ ask the user, then `pnpm deploy:prod`. Merging deploys nothing, so the production migration always runs before the production code.
- **Migrations are additive only**: new tables and new columns. A drop or rename goes in its own later PR, after the code that stops using the old shape is deployed, so the previous code always runs on the new schema.

**After abandoning a branch** that applied a migration to the test D1:

1. `git switch main && git pull --prune`.
2. `pnpm deploy:test`.
3. `pnpm api:db:reset:test`: the abandoned migration's tables are dropped with the rest.
4. `curl` a read endpoint of the test Worker, or open the 「測試」 app, and check that it returns the seed.

## Upgrading `cf`

Dependabot opens the `cf` PRs (ADR-0021). On each one, in order:

1. **`allowBuilds`**: `pnpm-workspace.yaml` lists every `workerd` version by name. Put each `workerd@` version that `pnpm-lock.yaml` now holds into the list, and drop the ones it no longer holds. A missing version fails `pnpm install` with `ERR_PNPM_IGNORED_BUILDS`, in CI too.
2. **Release notes**: read every version between the old and the new one, and list each breaking change that touches what this repo runs: `api/cloudflare.config.ts`, `--mode`, `.env` files, `CLOUDFLARE_ACCOUNT_ID`, and the commands in `scripts/` and `api/package.json`. Write in the PR body why each one does or does not apply.
3. **Checks**: `pnpm install`, then `pnpm check`. The Worker tests run the new `workerd`; see Smart App Control under Local run.
4. **Bad token**: `CLOUDFLARE_API_TOKEN=bad pnpm deploy:test`. It passes when step ① fails with an API error and the script exits non-zero: `scripts/run.ts` checks only the exit code of `migrations apply` and `deploy`, and the token fails before anything is written.

## Rollback

Three layers, from cheapest to last resort.

1. **Worker code**: deploy the recorded version ID at 100 %: `cf workers deployments create --worker <name> --strategy percentage --versions '[{"version_id":"<ID>","percentage":100}]'`. A secret change also creates a version, so the recorded ID can be that one.
2. **D1**: `cf d1 time-travel restore <D1 ID> --bookmark <bookmark>`. It drops every write after the bookmark: ask the user first. On the Free plan Time Travel reaches back 7 days.
3. **App**: the previous `.ipa` stays in R2 (below); ask the user to reinstall it.

## R2

| | Value |
|---|---|
| Bucket | `kuramai-apps`, location hint `apac` |
| Public URL | `https://pub-8ba43eb309f84ae8b75adc02b8998272.r2.dev` |
| SideStore source | `ios/source.json`: one entry per app, newest build only |
| 「測試」 | `ios/test/kuramai-test-<version>-<build>.ipa`, `ios/test/icon.png` |
| 「正式」 | `ios/prod/kuramai-<version>-<build>.ipa`, `ios/prod/icon.png` |

- **Upload**: only `.github/workflows/ios.yml`, through R2's S3 API. It reads `ios/source.json` through the S3 API too, not the public URL, whose cache could drop the other app's entry.
- **Credentials**: GitHub secrets `R2_ACCESS_KEY_ID` and `R2_SECRET_ACCESS_KEY`, from the R2 API token `kuramai-apps-ci-upload` ("Object Read & Write" on `kuramai-apps` only). The account ID is the repo variable `CLOUDFLARE_ACCOUNT_ID`. The local `cf auth login` token cannot create API tokens, so the user creates a new one in the dashboard (R2 → Manage API tokens) and sets both secrets with `gh secret set`. Ask the user first.
- **Reading**: `curl` the public URL. Deleting an object is a change outside the repo: ask first.
- Old `.ipa` files stay: they are the app rollback path.
