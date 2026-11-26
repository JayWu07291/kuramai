# Guard hook

A `PreToolUse` hook that makes the agent ask before a command that may change production (#148 decision 11). An API token cannot be limited to one D1 database, so this hook is the only thing between the agent and the production D1. Antigravity has no project-level permission file, so for Antigravity it is the only project-level guard.

## Files

| File | Role |
|---|---|
| `scripts/cloudflare-guard/rules.ts` | The rules: `decide` returns `"allow"`, `"ask"` or nothing (the agent's normal permission rules apply). The only copy of the rules. |
| `scripts/cloudflare-guard/claude.ts` | Claude Code adapter. Registered in `.claude/settings.json` on `Bash`, `PowerShell` and the Cloudflare MCP `execute`. |
| `scripts/cloudflare-guard/antigravity.ts` | Antigravity adapter. Registered in `.agents/hooks.json` on `run_command`. |
| `test/cloudflare-guard.test.ts` | The rules, command by command. |
| `test/cloudflare-guard-adapters.test.ts` | Both adapters: the same command gets the same decision on both sides. |

A change to a rule goes into `rules.ts` and its test, never into an adapter.

## What it decides

- **Allow**: `pnpm deploy:test`, `pnpm api:db:reset:test`, and a `cf` command that names only the test environment (`kuramai-test` or the test D1 ID).
- **Ask**: `pnpm deploy:prod`; any other `cf` or `wrangler` command that deploys, uploads or switches versions, touches a secret, restores, deletes, or writes a remote D1, including one that names no environment; every `wrangler` command of that kind (the test environment uses `cf` only); a `cf zero-trust` command other than `list`, `get` or `--help` (Access lives in the account both environments share); the Cloudflare MCP `execute`; input it cannot parse.
- A chain passes only when every part passes. Read-only commands, `--local` and `--dry-run` go to the normal permission rules.
- It reads only command text. It misses `curl` to the Cloudflare API and a command wrapped in another script or alias. For those the rule is the same: anything that changes production waits for the user.

## Each agent

| | Claude Code | Antigravity |
|---|---|---|
| Input | `tool_name`, `tool_input.command` | `toolCall.name`, `toolCall.args.CommandLine` |
| Allow | `permissionDecision: "allow"` | `decision: "auto_approve"` |
| Ask | `permissionDecision: "ask"` | `decision: "force_ask"`, never `"ask"` |
| Nothing to say | no output | `decision: "allow"`: "Allows the tool call to proceed, delegating to the next hook or default policy" (`hooks.md`) |
| Cloudflare MCP `execute` | the hook asks | turned off in `.agents/mcp_config.json` (`disabledTools`): the hook covers only `run_command`, and Antigravity's docs do not give MCP tool names for a matcher |

- Antigravity's `hooks.md` says `ask` "respects 'Always Allow' settings" and `force_ask` "always prompts, ignoring cached permissions". It does not say how either behaves under a preset. On Auto, `force_ask` shows the prompt with the hook's reason (the user's check on Windows). Turbo is unchecked.
- Antigravity runs a hook in `.agents/`, not the workspace root (the user's check on Windows; its docs do not say), so `.agents/hooks.json` runs `node ../scripts/cloudflare-guard/antigravity.ts`. A test runs that command from `.agents/`.
- A hook that exits non-zero blocks the command with the error, without a prompt (the user's check on Auto; its docs do not say).
- Auto can also prompt on its own. A prompt proves the hook works only when it shows the hook's reason.
- Claude Code: in auto mode an `"ask"` still shows the prompt with the hook's reason. A change to the script applies at once; a change to its entry in `.claude/settings.json` needs a new session or a review in `/hooks`.
