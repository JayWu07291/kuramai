---
name: claude-implementer
description: Run Claude Code via cmd/claudeimpl as the implementer subagent during implement-spec.
disable-model-invocation: true
---

# Claude Code Implementer

Only use this skill when explicitly requested by the user. Replace **implementer subagents** during `implement-spec` (step 4 frontier tickets and step 7 review-fix pass) with `go run ./cmd/claudeimpl`, keeping every other `implement-spec` step unchanged (task graph, exploration subagent, integration branch, draft PR, merger subagent, `code-review`, worktree cleanup).

`cmd/claudeimpl` isolates Claude Code from user skills, plugins, MCP servers, memory, `CLAUDE.md`, `CLAUDE_CODE_SIMPLE`, and `ANTHROPIC_API_KEY`, preserving `claude.ai` OAuth while allowing `Read,Edit,Write,Glob,Grep,Bash` in non-blocking `auto` permission mode (blocking `wrangler` and `git push`).

## Dispatching a ticket implementer (step 4)

1. Write the ticket prompt to the session scratch directory (`<appDataDir>/brain/<conversation-id>/scratch/`). Match built-in `implement-spec` implementer prompts:
   - Sparse **context pointers** only: exploration notes path, `gh issue view` commands for ticket and spec, relevant ADRs, repo docs (`AGENTS.md`, `CODING_STANDARDS.md`, `GLOSSARY.md`), and external skill files (`~/.agents/skills/tdd/SKILL.md`, `~/.agents/skills/ste-zht/SKILL.md` resolved to absolute paths).
   - For `app/ios` or MyGo work, include `DESIGN.md` (when touching `app/ios`), `.agents/skills/mygo-maintenance/SKILL.md`, `.agents/skills/mygo-docs/SKILL.md`, and `go run ./cmd/mygodocs`.
   - Branch instructions: confirm HEAD matches the integration branch, commit on `<ticket-branch>`, merge the integration branch tip into `<ticket-branch>` before reporting done.
   - Exact ticket scope, non-overlapping boundaries, and verification commands (`go test ./...`, `go run ./cmd/check`).

2. Launch each ready frontier ticket in parallel via `run_command` with `BypassSandbox: true` (network access), `WaitMsBeforeAsync: 500`, `NotificationTimeoutSeconds: 900`, and a trailing `# allow-shell`:

```pwsh
go run ./cmd/claudeimpl -base <integration-branch> -branch <ticket-branch> -prompt <prompt-file> -add-dir <scratch-dir> -add-dir ~/.agents/skills/tdd -add-dir ~/.agents/skills/ste-zht # allow-shell
```

Pass `-add-dir` for every directory outside the worktree referenced by the prompt. Pass `-cwd <existing-worktree>` (must be a linked worktree, never the primary checkout) instead of `-base`/`-branch` when re-running in an existing worktree. Pass `-model` or `-effort` only when overriding Claude Code defaults.

3. Wait reactively for background completion notifications. Do not poll.

4. Record the `worktree=<path>` line emitted on stderr (printed on both success and post-creation failure), hand `<ticket-branch>` to the merger subagent, and launch newly unblocked frontier tickets.

## Review-fix pass (step 7)

After `code-review` reports findings on the integration branch:

1. Write a fresh prompt file in the session scratch directory containing the review findings, affected file pointers, `AGENTS.md`, `CODING_STANDARDS.md`, `GLOSSARY.md`, `tdd/SKILL.md`, `ste-zht/SKILL.md`, and verification commands (`go run ./cmd/check`).
2. Launch a single fresh implementer off the integration branch tip (`-base <integration-branch> -branch <fix-branch>`), record its `worktree=<path>`, merge `<fix-branch>` into `<integration-branch>`, and re-run `go run ./cmd/check` and `code-review`.

## Cleanup (step 9)

Remove every recorded implementer worktree with `git worktree remove <path>` and delete merged ticket/fix branches.
