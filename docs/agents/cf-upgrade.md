# Upgrading `cf`

Dependabot opens the `cf` PRs (ADR-0021). CI runs neither `cf dev` nor `cf deploy`, so a green CI does not prove an upgrade. On each one, in order:

1. **`allowBuilds`**: `pnpm-workspace.yaml` lists each `workerd` version by name. Make it hold exactly the `workerd@` versions in `pnpm-lock.yaml`: add the new ones, drop the gone ones. Repeat after any other package change in the PR. A missing version fails `pnpm install` with `ERR_PNPM_IGNORED_BUILDS`, in CI too.
2. **Release notes**: read every version between the old and the new one (`packages/cli/CHANGELOG.md` in `cloudflare/cf`: the Dependabot body is truncated). List each breaking change that touches this repo: `api/cloudflare.config.ts`, `--mode`, the `CLOUDFLARE_*` variables and `.env*` files `cf` loads, the commands in `scripts/` and `api/package.json`, the local state directory, and the minimum versions `cf` requires of `wrangler` (in `api/package.json`). Add a PR comment that says why each one does or does not apply: Dependabot rewrites its own PR body when it rebases.
3. **Checks**: `pnpm install` and `pnpm check` both exit 0. The Worker tests run the new `workerd`; see Smart App Control in `cloudflare-cli.md`.
4. **Local run**: `pnpm api:db:reset:local` exits 0. It is the only check where `cf d1 migrations apply --local` and `cf dev` share one local D1.
5. **Exit codes**: in `api/`, run `cf d1 migrations apply <test D1 ID> --dir migrations --mode kuramai-test` and `cf deploy --mode kuramai-test`, each with `CLOUDFLARE_API_TOKEN=bad`. Both exit non-zero with an API error about the token, not an earlier error such as a version check. `cf()` in `scripts/run.ts` runs these two in `scripts/deploy.ts` and checks only the exit code. The bad token fails before anything is written.

A PR that changes these steps updates this doc in the same PR.
