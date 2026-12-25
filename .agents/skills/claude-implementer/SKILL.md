---
name: claude-implementer
description: Run Claude Code via cmd/claudeimpl as the implementer subagent during implement-spec.
disable-model-invocation: true
---

# Claude Code Implementer

Only run this skill when explicitly requested by the user. Replace **implementer subagents** during `implement-spec` (step 4 frontier tickets and step 7 review-fix pass) with `go run ./cmd/claudeimpl`, keeping every other `implement-spec` step unchanged (task graph, exploration subagent, integration branch, draft PR, merger subagent, `code-review`, worktree cleanup).

`cmd/claudeimpl` isolates Claude Code from user skills, plugins, MCP servers, memory, `CLAUDE.md`, `CLAUDE_CODE_SIMPLE`, `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_BASE_URL`, and alternate provider env vars, preserving `claude.ai` OAuth while allowing `Read,Edit,Write,Glob,Grep,Bash` in non-blocking `auto` permission mode (blocking `wrangler` and `git push` variants).

## Shared prompt contract

Write each implementer prompt file inside the conversation scratch directory (`<appDataDir>/brain/<conversation-id>/scratch/`, allocated to the agent; ask the user before writing to any other path outside the repo). Include only sparse **context pointers**:

- Exploration notes path (if created), `gh issue view` commands for ticket and spec, relevant ADRs, repo docs (`AGENTS.md`, `CODING_STANDARDS.md`, `GLOSSARY.md`), and external skills (`~/.agents/skills/tdd/SKILL.md`, `~/.agents/skills/ste-zht/SKILL.md` resolved to absolute paths).
- For `app/ios` or MyGo work: `DESIGN.md` (when touching `app/ios`), `.agents/skills/mygo-maintenance/SKILL.md`, `.agents/skills/mygo-docs/SKILL.md`, and `go run ./cmd/mygodocs`.
- Branch contract: confirm HEAD matches the integration branch, commit all changes on the assigned branch, merge the integration branch tip into that branch before reporting done.
- Exact scope, boundaries, and verification commands (`go test ./...`, `go run ./cmd/check`).

## Launching `cmd/claudeimpl`

Run each implementer via `run_command` with `BypassSandbox: true` (required on Windows because the standard sandbox blocks outbound network access to Claude API; keep only this command unsandboxed), `WaitMsBeforeAsync: 500`, `NotificationTimeoutSeconds: 900`, and a trailing `# allow-shell`:

```pwsh
go run ./cmd/claudeimpl -base <integration-branch> -branch <target-branch> -prompt <prompt-file> -add-dir <scratch-dir> -add-dir ~/.agents/skills/tdd -add-dir ~/.agents/skills/ste-zht # allow-shell
```

- Pass `-add-dir` for every directory outside the worktree referenced by the prompt.
- Pass `-cwd <existing-worktree>` (must be a linked worktree of this repo on a named branch, never the primary checkout) instead of `-base`/`-branch` only when re-running in an existing worktree.
- Pass `-model` or `-effort` only when overriding Claude Code defaults.
- Wait reactively for background completion notifications; do not poll.
- Record the `worktree=<path>` line printed on stderr (emitted on both success and post-creation failure).

## Frontier tickets (step 4)

Dispatch ready frontier tickets in parallel using the shared prompt contract and launch command above. Hand each finished `<ticket-branch>` to the merger subagent and launch newly unblocked frontier tickets.

## Review-fix pass (step 7)

After `code-review` reports findings on the integration branch, launch a single fresh implementer off `<integration-branch>` (`-base <integration-branch> -branch <fix-branch>`) using the shared prompt contract plus the review findings and affected file pointers. Merge `<fix-branch>` into `<integration-branch>`, then re-run `go run ./cmd/check` and `code-review`.

## Cleanup (step 9)

Remove every recorded implementer worktree with `git worktree remove <path>` (the default temp worktree directory is deleted completely) and delete merged ticket/fix branches.
