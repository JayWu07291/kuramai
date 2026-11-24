# Workflow

How an issue becomes a merged PR. The skills named here (`tdd`, `code-review`, `diagnosing-bugs`, `prototype`) carry their own steps; this doc says when to call them and what this repo adds.

## Sessions

- **One issue, one session up to the PR.** The user opens a fresh session and types `/implement <issue url>`. Planning stays in the wayfinder session. The session ends when the PR is open and, when the PR needs a device check, the 「測試」 app is built.
- **After the PR**: new behaviour and fixes from the device check are done in a new session on the same PR. It switches to the PR's branch in place of steps 1–3 of Start, and starts from the PR body and `git diff main...HEAD`. The report of the session that ends gives the exact text to type into it. In #235, the one feedback round done in the first session (29 calls) took 40% of its cache reads.
- **Subagents** are for review, bug hunts and research only. Code is written in a session that owns the issue or continues its PR.
- **A session starting a coding session**: only when the user asks. The new session works in its own worktree, never in the main checkout. Its first message carries the whole task: the steps or skill to follow, the branch and PR rules, the stop-and-ask cases, and how it reports progress and questions to the user. The user answers the new session directly.
- **Parallel work** runs in a worktree: `claude --worktree <branch>`, created under `.claude/worktrees/`. Any test or typecheck config that matches files from the repo root must exclude `.claude/worktrees/`, or each worktree's copy is collected again. The current Vitest and `tsc` configs already do; Go skips dot-directories on its own. Remove a worktree with `git worktree remove` after its session ends: a running session keeps the folder locked. A worktree session already runs in the worktree: use relative paths. A `cd` to the worktree's absolute path chained with a loop makes Claude Code refuse the command as too complex to verify (8 refusals in one session).
- **Sessions in the main checkout** share it, so run one coding session there at a time, and end with `git switch main && git pull --prune`. #102 left the checkout on its own branch, and the next check ran on that branch.

## Areas

Each implementation ticket has a line "會改的區域" naming the areas it changes (e.g. `rules/`, `worker/`, `app/ios/`). Tickets whose areas overlap are ordered with blocking.

**Splitting a spec into tickets** follows ports and adapters, and this overrides the `to-tickets` skill's vertical slices. Core tickets come first: `rules/`, `syncer/`, `screen/`, the Worker, each tested at its seam with no GUI. Layout tickets (`app/ios/`, later the Windows app) come last, blocked by the core tickets they draw. A layout ticket only arranges what the screen state gives; when it needs more data, the gap goes back into a core ticket. #231 split this way: #237 and #238 (core), then #292 (layout).

Shared docs are not an area: `CLAUDE.md`, `GLOSSARY.md`, `CODING_STANDARDS.md`, `docs/agents/`. An edit to them rides on the PR in progress. Rebase on `main` before pushing, resolve any conflict yourself, and say so in the PR.

## Start

1. `git switch main && git pull --prune`, then delete merged branches: `git branch --format '%(refname:short) %(upstream:track)' | awk '$2=="[gone]"{print $1}' | xargs -r git branch -d`.
2. Check `gh pr list --author @me` for a PR whose CI failed.
3. Branch as `<type>/<issue-number>-<short-slug>` (e.g. `feat/12-entry-tags`), or `<type>/<short-slug>` for work without an issue.
4. For a screen that waits for the network, write down 3 things before the code: what the screen becomes right after the tap, on success, and on failure. Ask the user for any of them the issue leaves out.

## Build

- **Reading**: read a package's interface with `go doc -all ./<package>` first, then open only the files you will change and those whose internal behaviour you need. `rules/`, `syncer/` and `screen/` are 147 KB of non-test source and 22 KB of `go doc -all`. Of a parent spec, read only the sections the issue names.
- **TDD** with the `tdd` skill, red before green:
  - Go rules package: every change, at seam 1 (the package's public API).
  - New Worker: the seam 2 test first.
  - The seams, their fakes and the old seams are in `docs/agents/testing.md`.
  - App layout: no TDD. Verify it with the screen check below.
- Run `pnpm typecheck` (or `go vet ./...`) and single test files often, and `pnpm check` once at the end. `pnpm check` (`scripts/check.ts`) runs the steps of CI's `ts` and `go` groups one after another (CI runs the 2 groups at once), and stops at the first failure: `tsc`, `comments` (the comment ratchet, `scripts/comments.ts`), Vitest, the `gofmt` check, `golangci-lint`, `go vet`, `go test ./...`, `GOOS=windows go build ./...`. `pnpm check ts` runs only the first 3 steps, `pnpm check go` only the Go steps. The `gofmt` check covers only the directories `go list ./...` prints: `gofmt -l .` also scans `node_modules` and `.claude/worktrees`.
- After changing `.github/workflows/`, run `go tool -modfile=tools/go.mod actionlint`. A `go run …actionlint@<version>` downloads code at run time, and the auto mode classifier denies it.
- A bug goes through `diagnosing-bugs`; an open design question goes through `prototype`.
- **Commits**: one commit per step of the issue, in the format in `CLAUDE.md`.
- **Progress**: a long session keeps a checklist in the PR body.

## Screen and device checks

- **Windows app**: the agent starts it, screenshots it and measures it.
- **iPhone app**: only the user can check it. There are exactly 2 apps, "正式" and "測試". "測試" has a built-in version switch: use it to compare content or designs, and as the diagnostic build. Ship every PR and experiment through these 2 apps, on their existing bundle IDs. Add an app extension only after counting the App IDs it uses.
  - SideStore FAQ: a free Apple ID holds 3 apps at once, SideStore itself included. AltStore FAQ: at most 10 App IDs a week, and each extension takes one more.
  - Uninstalling and reinstalling the same bundle ID takes no new App ID (user's check in SideStore's "View App IDs", #232, 2026-11-20).

### Building the 「測試」 app

Build it only when the PR needs a device check: macOS minutes are limited. The workflow is `.github/workflows/ios.yml`; what it does and why is in `docs/agents/mygo.md`.

1. Push the branch.
2. `gh workflow run ios.yml --ref <branch>`. The workflow must already exist on `main`.
3. `gh run watch <run id>` until it ends. The run's summary lists the version, the build number (the run number), the `.ipa` URL and the source URL.
4. Write in the PR's 「需要你做的事」: the branch, the build number, and what to check on the iPhone. The user updates in SideStore (`docs/iphone.md`).

- The last build wins: one 「測試」 app serves every branch, like the test Worker. Tell the user which branch you build.
- Deploy the branch's Worker first (`pnpm deploy:test`) when the app needs it.
- Reset the test D1 (`pnpm api:db:reset:test`, "Seed data and reset" in `docs/agents/cloudflare-cli.md`) when the shape of a transaction's `input` changed after the last reset. In #236 the test D1 still had a seed from before ADR-0012, without `marketRate`, so every edit of a foreign transaction failed on the device. `cf d1 query` on `d1_migrations` (`applied_at`) shows when the last reset ran.
- 「測試」's version is `<major>.<minor>.<build number>`; the build number is the run number (see `docs/agents/mygo.md`, "Version numbers").
- 「正式」 builds from an `ios-v<major>.<minor>.<patch>` tag. Ask the user before pushing the tag. Each tag must raise the version, or SideStore offers no update.
- **macOS minutes**: about 193 a month; one build takes about 1 minute (#144). `gh` cannot read the month's usage (no `user` scope). When the minutes run out, stop building 「測試」 this month; only 「正式」 tags still build. Say so in the PR, and leave the device check for next month.
- A failed build: read the failing step's log with `gh run view <run id> --log-failed`. A build that fails twice in the same step is a stop-and-ask.

## Review

1. Run the `code-review` skill before opening the PR.
2. Then dispatch 1 subagent to hunt bugs with exactly this prompt: 「只列出會擋下合併的問題。每一項寫檔案和行號、錯在哪裡、如何證明它會失敗。」
3. Fix and review again, at most 3 rounds. If round 3 still has findings, stop and ask.
   - Commit each round's fixes as 1 commit. From round 2 on, the review covers only that commit (`git show HEAD`): give it with `SendMessage` to the subagent that hunted bugs in round 1.
   - Skip round 3, and count the review as done, when round 2's fix has a test that went red, then green, and changes only 1 place.

**Dispatching**: every subagent prompt asks it to mark what it could not confirm and say where it looked. Check a subagent's evidence before using its answer.

## Merge

Work lands on `main` only through a PR; a ruleset blocks direct pushes and requires the `check` and `closes-issue` checks.

CI (`.github/workflows/ci.yml`) is 1 job, `check`, on the self-hosted runners below. After checkout and `code-changed`, one step runs both groups of `scripts/check.ts` at once:

- `node scripts/check.ts go` in the background: the `gofmt` check, `golangci-lint`, `go vet`, `go test`, `GOOS=windows go build`. Its output goes to a file and is printed after `ts` ends, so the two outputs do not mix.
- `pnpm install` and `pnpm check ts`: `tsc`, `comments`, Vitest. Vitest needs Go: `api/vitest.config.ts` runs `go run ./cmd/seed`.
- The step fails when either group fails; its last line is `ts=<exit code> go=<exit code>`.

Why 1 job (#288): the runner uploads each step's log one by one, about 1.2 s each, and a job that waits for others queues and starts again. With 3 jobs (`ts`, `go`, and `check` waiting for both), a run took 67 s, of which about 25 s was checking; with 1 job it takes about 30 s. Vitest (Duration about 14 s, default worker count) is now the longest part. Keep the job's step count low: every step, including an action's post step, adds an upload.

`code-changed` (`.github/actions/code-changed`) decides whether code changed. On a PR it diffs the merge commit against its first parent (checkout needs `fetch-depth: 2`); when every changed file is a doc (`*.md` or under `docs/`), the check step is skipped and the job still passes (#170, #155). A push to `main` always runs it.

The step lists live in `scripts/check.ts`; `pnpm check` with no argument runs both groups in order. Without `GOLANGCI_LINT` set, `scripts/check.ts` runs golangci-lint with `go tool -modfile=tools/go.mod`; the runner's Go build cache keeps the compiled binary. CI uses no GitHub cache and no `setup-*` action: Node, pnpm and Go are installed on the runner (see "Packages" below), and each runner keeps its caches on local disk.

- **Scope**: one issue is one PR. Small related fixes may share a PR that closes each issue (`Closes #71, Closes #72`). Split an issue into `Part of #N` PRs only when a human step sits between them (a `ready-for-human` issue, a deploy the user must try on the iPhone); the last PR says `Closes #N`.
- **Open**: write the PR title and body with the `/pr` skill (body has `Closes #<issue-number>`), then `git push -u origin <branch> && gh pr create --title "…" --body-file <file>`.
- **Auto-merge**: a PR whose Merge Danger says `Door: two-way` and that is not high-risk and needs no device check gets `gh pr merge --auto --merge`, run as its own command (`.claude/settings.json` allows exactly that command). Send exactly that text, run from the repo root: no `cd`, no `&&`, no PR number. Any other text misses the allow rule, and the auto mode classifier then denies it as "Merge Without Review" (#163). GitHub merges once CI passes and deletes the remote branch; move on without waiting. For a one-way door or a device check, leave the merge to the user.
- **High-risk changes** get no auto-merge: a D1 migration or schema change, sign-in, CI, a fork's version. Paste the evidence in the PR (test output, device screenshots, `curl` results) and leave the merge to the user.

### Self-hosted runner

Since #288, `ci.yml` and `pr-body.yml` run on `runs-on: [self-hosted, kuramai-wsl]`, so they use no GitHub Actions minutes. `ios.yml` stays on `macos-latest`. Before #288, CI ran 3 jobs on 2-vCPU GitHub runners with GitHub caches, `setup-*` actions and `VITEST_MAX_WORKERS=4` (#272, #275); moving back means restoring that setup from git history, not only changing `runs-on`.

- **Where**: the WSL distro `Ubuntu-Runner` (Ubuntu 24.04, 20 cores, 15 GB) on the user's Windows PC. It holds 2 runners, `wsl-runner-1` in `~/actions-runner` and `wsl-runner-2` in `~/actions-runner-2`, both systemd services (`actions.runner.JayWu07291-kuramai.wsl-runner-*`) running as user `gh-runner`. A PR starts 2 jobs at once (`check` and `closes-issue`), one per runner. The Windows scheduled task `PC24x7-WSLRunnerKeepAlive` starts the distro at boot and keeps it running; without an attached `wsl.exe` process, WSL stops the distro and the runners with it.
- **Offline**: when the PC is off or the distro is stopped, jobs queue and never fall back to GitHub. Check with `gh api repos/JayWu07291/kuramai/actions/runners --jq '.runners[]|"\(.name) \(.status)"'`; start the distro with the scheduled task (`Start-ScheduledTask PC24x7-WSLRunnerKeepAlive`). Changing the distro or the task is outside the repo: ask the user first.
- **Setup files**: `.github/runner/` holds what runs in the distro. `install.sh` (as root) installs the packages below, the cleanup script and its timer, caps journald at 200 MB, and writes each runner's `.env`. The distro has automount off, so pipe the folder in: `tar -C .github/runner -cf - . | wsl.exe -d Ubuntu-Runner -u root -- bash -c 'rm -rf /root/runner-setup && mkdir /root/runner-setup && tar -xf - -C /root/runner-setup && bash /root/runner-setup/install.sh'`. Run it again after editing any file there, and to upgrade Node within 24.x.
- **Packages**: `git`, `curl`, `jq`, `build-essential`, `unzip`, `zstd`, Node 24 (NodeSource apt), `golang-go`, and `pnpm@12` from npm. The repo still decides the versions:
  - pnpm switches itself to the `packageManager` version in `package.json`.
  - Go: `GOTOOLCHAIN=auto` in each runner's `.env` makes the system Go (1.22) download the toolchain that `go.mod` names. The check step puts that toolchain's `bin` first on `PATH` (`go env GOROOT`), because `scripts/check.ts` calls `gofmt` directly and the system `gofmt` is 1.22.
  - Node: whatever 24.x `install.sh` last installed; `engines` in `package.json` needs at least 24.22.0.
- **One home per runner**: each runner's `.env` sets `HOME=<runner dir>/home` and `TMPDIR=<runner dir>/tmp`, so jobs on the 2 runners share no files. Two CI runs from different refs run at once; with a shared `/tmp`, the second golangci-lint fails with `parallel golangci-lint is running` (its lock file is `$TMPDIR/golangci-lint.lock`).
- **Cleanup**: nothing on the runner grows for more than a week.
  - Every day, `systemd-tmpfiles-clean.timer` deletes files older than 1 day in each runner's `tmp` (rule in `/etc/tmpfiles.d/gh-runner.conf`). Vitest leaves `miniflare-assets-*` there. A job hook would add a step, and so a log upload, to every job.
  - Every Sunday 04:00, `gh-runner-cleanup.timer` runs `cleanup.sh`. It waits up to 30 minutes for both runners to be idle, stops them, deletes `_work/_tool`, everything in each `home` and `tmp`, and `_diag` logs older than 7 days, then starts them again. The first CI on each runner after it downloads the Go toolchain, the Go modules and the pnpm packages again and rebuilds golangci-lint: about 55–75 s instead of 30 s.
  - What stays: the runner itself and the `_work/kuramai` checkout, about 1.4 GB and 0.7 GB; the checkout is reused, not added to.
- **Labels**: `.github/actionlint.yaml` lists `kuramai-wsl`; add any new runner label there too.

## End-of-session report

The first section is always 「需要你做的事」: decisions, approvals, device checks. Write 「無」 when there are none. Report the rest with the `ste-zht` result template.
