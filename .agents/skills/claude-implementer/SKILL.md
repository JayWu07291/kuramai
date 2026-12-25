---
name: claude-implementer
description: Run Claude Code via cmd/claudeimpl as the implementer subagent during implement-spec.
disable-model-invocation: true
---

# Claude Code Implementer

Use `go run ./cmd/claudeimpl` for **implementer subagents** during `implement-spec` (step 4 frontier tickets and step 7 review-fix pass). Keep every other `implement-spec` step unchanged (task graph, exploration subagent, integration branch, draft PR, merger subagent, `code-review`, worktree cleanup).

`cmd/claudeimpl` launches `claude -p` with `--safe-mode`, `--disable-slash-commands`, `--setting-sources ""`, `--strict-mcp-config`, `--no-session-persistence`, `--tools Read,Edit,Write,Glob,Grep,Bash`, `--permission-mode auto`, `--permission-prompts none`, and `--disallowedTools "Bash(wrangler *)" "Bash(git push *)"`, isolating Claude Code from user skills, plugins, MCP servers, memory, and `CLAUDE.md`.

## Dispatching an implementer

1. Write the ticket prompt to a file outside the repo (for example in the session scratch directory). Match built-in `implement-spec` implementer prompts:
   - Sparse **context pointers** only: exploration notes path, `gh issue view` commands for ticket and spec, relevant ADRs, repo docs (`AGENTS.md`, `CODING_STANDARDS.md`, `GLOSSARY.md`), and external skill files (`~/.agents/skills/tdd/SKILL.md`, `~/.agents/skills/ste-zht/SKILL.md` resolved to absolute paths). Include `DESIGN.md` and `.agents/skills/mygo-maintenance/SKILL.md` only when the ticket touches `app/ios`.
   - Branch instructions: confirm HEAD matches the integration branch, commit on `<ticket-branch>`, merge the integration branch tip into `<ticket-branch>` before reporting done.
   - Exact ticket scope, non-overlapping boundaries, and verification commands (`go test ./...`, `go run ./cmd/check`).

2. Launch each ready frontier ticket in parallel via `run_command` with `BypassSandbox: true` (network access), `WaitMsBeforeAsync: 500`, `NotificationTimeoutSeconds: 900`, and a trailing `# allow-shell`:

```pwsh
go run ./cmd/claudeimpl -base <integration-branch> -branch <ticket-branch> -prompt <prompt-file> -add-dir <notes-dir> -add-dir ~/.agents/skills/tdd -add-dir ~/.agents/skills/ste-zht # allow-shell
```

Pass `-add-dir` for every directory outside the worktree referenced by the prompt. Pass `-cwd <existing-worktree>` instead of `-base`/`-branch` when re-running in an existing worktree. Pass `-model` or `-effort` only when overriding Claude Code defaults.

3. Wait reactively for background completion notifications. Do not poll.

4. Record the `worktree=<path>` line emitted on stderr, hand `<ticket-branch>` to the merger subagent, and launch newly unblocked frontier tickets.

## Cleanup

In `implement-spec` step 9, remove every recorded implementer worktree with `git worktree remove <path>` and delete merged ticket branches.
