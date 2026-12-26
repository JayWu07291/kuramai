# Issue tracker: TanStack Source

Issues and specs for this repo live on TanStack Source (`JayWu07291/kuramai`). Use the `src` CLI for all issue and PR operations.

## Conventions

- **Create an issue**: `src issue create --title "..." --body "..."` (or `--body-file -` with a quoted heredoc).
- **Read an issue**: `src issue view <number> --json number,title,body,labels,comments`.
- **List issues**: `src issue list --state open --json number,title,labels --jq '[.[] | {number, title, labels: [.labels[].name]}]'` with appropriate `--label` and `--state` filters.
- **Make an issue a sub-issue of a parent**: TanStack Source has no native sub-issue API. Put `Part of #<parent>` at the top of the child body and list children in the parent body.
- **Blocking**: TanStack Source has no native issue dependency API. Put a `Blocked by: #<n>, #<n>` line at the top of the child body. A ticket is unblocked when every blocker is closed.
- **Count open blockers**: read each `#<n>` from the `Blocked by:` line and check `src issue view <n> --json state --jq .state`; 0 open blockers means startable.
- **Comment on an issue**: `src issue comment <number> --body "..."`
- **Apply / remove labels**: `src issue edit <number> --add-label "..."` / `--remove-label "..."`
- **Close**: post the explanation with `src issue comment <number> --body "..."`, then `src issue close <number>`.
- **Open a PR**: branches named `<type>/<n>-*` require `Closes #<n>` (or `Part of #<n>`) in the PR body. Pre-check title and body with `go run ./cmd/check privacy-guard --stdin PR`.

Infer the repo from `git remote -v`; `src` does this automatically when run inside a clone.

File issues only into the user's own repo. Before the first `src issue create` of a session, verify the target with `src repo view --json nameWithOwner` and confirm it with the user if it is not their repo.

## Pull requests as a triage surface

**PRs as a request surface: no.** _(Set to `yes` if this repo treats external PRs as feature requests; `/triage` reads this flag.)_

When set to `yes`, PRs run through the same labels and states as issues, using the `src pr` equivalents:

- **Read a PR**: `src pr view <number> --comments`, and `src pr diff <number>` for the diff.
- **Comment / label / close**: `src pr comment`, `src pr edit --add-label`/`--remove-label`, `src pr close`.

TanStack Source shares one number space across issues and PRs, so a bare `#42` may be either: resolve with `src pr view 42` and fall back to `src issue view 42`.

## When a skill says "publish to the issue tracker"

Create a TanStack Source issue.

## When a skill says "fetch the relevant ticket"

Read it as in **Read an issue** above.

## Wayfinding operations

Used by `/wayfinder`. The **map** is a single issue with **child** issues as tickets.

- **Map**: a single issue labelled `wayfinder:map`, holding the Notes / Decisions-so-far / Fog body. `src issue create --label wayfinder:map`.
- **Child ticket**: add the child to a task list in the map body and put `Part of #<map>` at the top of the child body. Labels: `wayfinder:<type>` (`research`/`prototype`/`grilling`/`task`). Once claimed, the ticket is assigned to the driving dev.
- **Blocking**: see **Blocking** under Conventions.
- **Frontier query**: list the map's open children (`src issue list --state open`, scoped to the map's task list), drop any with an open blocker (see **Count open blockers**) or an assignee; first in map order wins.
- **Claim**: `src issue edit <n> --add-assignee @me`, the session's first write.
- **Ask**:
  - One atomic decision per option and per yes/no question; split any bundled clause or implied rule into its own question.
  - Ask facts only the user knows (hardware, encryption, concurrency habits, cloud services) first, with no recommended answer, before asking design questions that depend on them.
  - Verify technical claims used to justify a recommendation (latency, binary size, feature support, concurrency, API limits) by inspecting source or running a minimal scratch benchmark on the real API path (never an empty `_` import) and cite the observed numbers; mark unverified claims `未實測` and exclude them from recommendations.
  - Pair each high-cost architectural recommendation with one concrete failure scenario and its mitigation cost.
- **Pre-confirm audit** (before presenting the final summary):
  - Check new decisions with `rg` against `GLOSSARY.md`, `docs/adr/`, and core packages for conflicts.
  - When superseding an ADR, verify line-by-line which standing rules inside it stay active.
  - Verify both iPhone and Windows PC sides whenever a decision touches local files, paths, encryption, concurrency, backup, or test/prod isolation.
- **Resolve**: `src issue comment <n> --body "<answer>"`, then `src issue close <n>`, then append a context pointer (gist + link) to the map's Decisions-so-far.
  - The source sits on each decision in the answer: 使用者說的 (the user's words), 使用者選的 (an option the user picked, at its question's scope), or 模型依規則決定的 (the agent's call under a cited repo rule with file path or ADR number; user preferences stated in conversation are `使用者說的`, never a blanket rule for unasked decisions). These labels stay in Chinese: the answer is written in zh-TW. The labels replace any blanket line that the user made every decision.
