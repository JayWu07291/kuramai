# Issue tracker: TanStack Source

Issues and PRs live on TanStack Source (`JayWu07291/kuramai`). Use the `src` CLI for all issue and PR operations.

## Conventions

- **Sub-issues**: TanStack Source has no native sub-issue API. Put `Part of #<parent>` at the top of the child body and list children in the parent body.
- **Blockers**: TanStack Source has no native dependency API. Put `Blocked by: #<n>, #<n>` at the top of the child body. An issue is unblocked when every blocker is closed.
- **Open a PR**: branches named `<type>/<n>-*` require `Closes #<n>` (or `Part of #<n>`) in the PR body. Pre-check title and body with `go run ./cmd/check privacy-guard --stdin PR`.
- **Shared number space**: `#N` may be a PR or an issue. Resolve with `src pr view N`, falling back to `src issue view N`.
- **Target check**: before the first `src issue create` of a session, verify the target with `src repo view --json nameWithOwner` and confirm with the user if it is not their repo.
