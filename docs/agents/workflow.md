# Workflow

How an issue becomes a merged PR. The skills named here (`tdd`, `code-review`, `diagnosing-bugs`, `prototype`, `pr`) carry their own steps; this doc says when to call them and what this repo adds.

## Sessions

- **One issue, one session up to the PR.** Planning stays in the planning session. The session ends when the PR is open and, when the PR needs a device check, the 「測試」 app is built.
  - Claude Code: start it as `/implement <issue url>`.
- **After the PR**: new behaviour and fixes from the device check are done in a new session on the same PR. It switches to the PR's branch in place of steps 1–3 of Start, and starts from the PR body and `git diff main...HEAD`. The report of the session that ends gives the exact text to type into it.
- **Subagents** are for review, bug hunts and research only. Code is written in a session that owns the issue or continues its PR.
- **Starting another coding session**: only when the user asks. Its first message carries the whole task: the steps or skill to follow, the branch and PR rules, the stop-and-ask cases, and how it reports to the user. The user answers the new session directly.
- **This repo's rules win over a general skill's.** `/implement` ends with a commit; here the session goes on through Review and Merge until the PR is open. For `prototype` on a design ticket, see `design-board.md`.

### Worktrees

- **One agent, one worktree, one branch.** Two agents never share a branch or a working directory, whether both are Claude Code, both Antigravity, or one of each. A coding session that another session or the user starts beside a running one runs in its own worktree.
  - Claude Code: `claude --worktree <branch>` creates it under `.claude/worktrees/`.
  - Antigravity: start the conversation in the project's "New worktree mode"; a subagent gets its own worktree with the workspace option `branch`.
- A session in a worktree already runs there: use relative paths.
  - Claude Code refuses a `cd` to the worktree's absolute path chained with other commands as too complex to verify.
- Any test or typecheck config that matches files from the repo root must exclude the worktree folder (`.claude/worktrees/`), or each worktree's copy is collected again. Go skips dot-directories on its own.
- Remove a worktree with `git worktree remove` after its session ends: a running session keeps the folder locked.
- **The main checkout** holds at most one agent at a time. A session there ends with `git switch main && git pull --prune`, so the checkout is back on `main`.

## Areas

Each implementation ticket has a line 「會改的區域」 naming the areas it changes (e.g. `rules/`, `api/`, `app/ios/`). Tickets whose areas overlap are ordered with blocking.

**Splitting a spec into tickets** follows ports and adapters, and this overrides the `to-tickets` skill's vertical slices. Core tickets come first: `rules/`, `syncer/`, `screen/`, the Worker, each tested at its seam with no GUI. Layout tickets (`app/ios/`, later the Windows app) come last, blocked by the core tickets they draw. A layout ticket only arranges what the screen state gives; when it needs more data, the gap goes back into a core ticket.

Shared docs are not an area: `AGENTS.md`, `GLOSSARY.md`, `CODING_STANDARDS.md`, `docs/agents/`. An edit to them rides on the PR in progress. Rebase on `main` before pushing, resolve any conflict yourself, and say so in the PR.

## Start

1. `git switch main && git pull --prune` (in the main checkout; a worktree starts from `origin/main`), then delete merged branches: `git branch --format '%(refname:short) %(upstream:track)' | awk '$2=="[gone]"{print $1}' | xargs -r git branch -d`.
2. Check `gh pr list --author @me` for a PR whose CI failed.
3. Branch as `<type>/<issue-number>-<short-slug>` (e.g. `feat/12-entry-tags`), or `<type>/<short-slug>` for work without an issue.
4. For a screen that waits for the network, write down 3 things before the code: what the screen becomes right after the tap, on success, and on failure. Ask the user for any of them the issue leaves out.

## Build

- **Reading**: read a package's interface with `go doc -all ./<package>` first, then open only the files you will change and those whose internal behaviour you need. Of a parent spec, read only the sections the issue names.
  - One Go function: `go doc -u -src ./<package> <name>`. It matches names case-insensitively, so `buildHome` prints the exported `BuildHome`; read such a twin by its `ast-grep outline` line range.
- **TDD** with the `tdd` skill, red before green:
  - Go rules package: every change, at seam 1 (the package's public API).
  - Worker (`api/`): the seam 2 test first.
  - The seams and their fakes are in `docs/agents/testing.md`.
  - App layout: no TDD. Verify it with the screen check below.
- Run `pnpm typecheck` (or `go vet ./...`) and single test files often, and `pnpm check` once at the end. `pnpm check ts` and `pnpm check go` run one group; the steps are in `scripts/check.ts`.
- **Multi-line scripts**, for every agent:
  - A few changes in 1 file: the agent's edit tool.
  - Changes in many files, or many similar new files: write the script to a file in a scratchpad folder outside the repo (Claude Code: the session's scratchpad; Antigravity: the conversation's scratch directory, `~/.gemini/antigravity/brain/<conversation id>/scratch`), then run `node <file>`. A Python script runs with `uv run` (`AGENTS.md`).
  - A heredoc only for a commit message of a few lines.
  - Why: a Claude Code worktree session refuses `python - <<EOF` and a multi-line `node -e`; Antigravity runs commands in PowerShell 7+, which has no heredoc.
- A bug goes through `diagnosing-bugs`; an open design question goes through `prototype`.
- **Commits**: one commit per step of the issue, in the format in `AGENTS.md`.
- **Progress**: a long session keeps a checklist in the PR body.

## Screen and device checks

- **Windows app**: the agent starts it, screenshots it and measures it.
- **iPhone app**: only the user can check it. There are exactly 2 apps, 「正式」 and 「測試」. 「測試」 has a built-in version switch: use it to compare content or designs, and as the diagnostic build. Ship every PR and experiment through these 2 apps, on their existing bundle IDs. Add an app extension only after counting the App IDs it uses.
  - SideStore FAQ: a free Apple ID holds 3 apps at once, SideStore itself included. AltStore FAQ: at most 10 App IDs a week, and each extension takes one more.
  - Uninstalling and reinstalling the same bundle ID takes no new App ID.

### Building the 「測試」 app

Build it only when the PR needs a device check: macOS minutes are limited. The workflow is `.github/workflows/ios.yml`; what it does is in `docs/agents/mygo.md`, and its patch step in `docs/agents/mygo-patch.md`.

1. Push the branch.
2. `gh workflow run ios.yml --ref <branch>`. The workflow must already exist on `main`.
3. `gh run watch <run id>` until it ends. The run's summary lists the version, the build number (the run number), the `.ipa` URL and the source URL.
4. Write in the PR's 「需要你做的事」: the branch, the build number, and what to check on the iPhone.

- The last build wins: one 「測試」 app serves every branch, like the test Worker. Tell the user which branch you build.
- Deploy the branch's Worker first (`pnpm deploy:test`) when the app needs it, and reset the test D1 when the input shape changed ("Seed data and reset" in `cloudflare-cli.md`). `cf d1 query` on `d1_migrations` (`applied_at`) shows when the last reset ran.
- 「正式」 builds from an `ios-v<major>.<minor>.<patch>` tag. Ask the user before pushing the tag. Each tag must raise the version, or SideStore offers no update.
- **macOS minutes**: about 193 a month, about 1 a build. `gh` cannot read the month's usage. When the minutes run out, stop building 「測試」 this month; only 「正式」 tags still build. Say so in the PR, and leave the device check for next month.
- A failed build: read the failing step's log with `gh run view <run id> --log-failed`. A build that fails twice in the same step is a stop-and-ask.

## Review

1. Before opening the PR, start both reviews at the same time: dispatch 1 subagent in the background to hunt bugs with exactly this prompt: 「只列出會擋下合併的問題。每一項寫檔案和行號、錯在哪裡、如何證明它會失敗。」, then run the `code-review` skill while it works.
2. Fix and review again, at most 3 rounds. If round 3 still has findings, stop and ask.
   - Each round fixes every finding of that round, minor ones too. Only a finding that needs the user's decision goes into 「需要你做的事」.
   - Commit each round's fixes as 1 commit. From round 2 on, the review covers only that commit (`git show HEAD`), given to the subagent that hunted bugs in round 1. Claude Code: send it with `SendMessage`. Antigravity: `send_message` to that subagent's conversation ID.
   - Skip round 3, and count the review as done, when round 2's fix has a test that went red, then green, and changes only 1 place.

**Dispatching**: every subagent prompt asks it to mark what it could not confirm and say where it looked. Check a subagent's evidence before using its answer.

## Merge

Work lands on `main` only through a PR; a ruleset blocks direct pushes and requires the `check` and `closes-issue` checks. CI (`.github/workflows/ci.yml`) runs `scripts/check.ts` on the self-hosted runners (`.github/runner/README.md`). A PR whose every changed file is a doc (`*.md` or under `docs/`) skips the check step and still passes; the agent doc sizes (`scripts/doc-sizes.ts`) are checked on every PR.

- **Scope**: one issue is one PR. Small related fixes may share a PR that closes each issue (`Closes #71, Closes #72`). Split an issue into `Part of #N` PRs only when a human step sits between them (a `ready-for-human` issue, a deploy the user must try on the iPhone); the last PR says `Closes #N`.
- **Open**: write the PR title and body with the `pr` skill (body has `Closes #<issue-number>`), then `git push -u origin <branch> && gh pr create --title "…" --body-file <file>`.
- **Auto-merge**: a PR whose Merge Danger says `Door: two-way`, that is not high-risk and needs no device check, gets `gh pr merge --auto --merge`, run as its own command from the repo root: no `cd`, no `&&`, no PR number (`.claude/settings.json` allows exactly that text; Claude Code's auto mode denies any other merge command). GitHub merges once CI passes and deletes the remote branch; move on without waiting. For a one-way door or a device check, leave the merge to the user.
- **High-risk changes** get no auto-merge: a D1 migration or schema change, sign-in, CI, a fork's version. Paste the evidence in the PR (test output, device screenshots, `curl` results) and leave the merge to the user.

## End-of-session report

The first section is always 「需要你做的事」: decisions, approvals, device checks. Write 「無」 when there are none. Report the rest with the `ste-zht` result template.
