---
name: delete-comment
description: Delete one batch of the code comments the ratchet still allows, after moving decisions to ADRs and filing issues for hacks.
disable-model-invocation: true
---

# Delete comments

The codebase carries no comments (`CODING_STANDARDS.md`). `scripts/comment-baseline.json` holds a hash of each remaining comment, and `pnpm check` fails on any comment outside it. Each run deletes one **batch**: every comment in one area, classified one by one. Follow `docs/agents/workflow.md` for the branch, commits, review and PR.

## 1. Pick the batch

The user may name the area. Otherwise sum the baseline by top-level directory and take the smallest area left, or one subdirectory of a large area (`rules/`, `web/src/`, `worker/src/`), so the batch stays under about 150 comments:

```sh
node -e 'const b=require("./scripts/comment-baseline.json");const s={};for(const[f,n]of Object.entries(b)){const k=f.split("/").slice(0,2).join("/");s[k]=(s[k]||0)+n.length}console.log(s)'
```

List the batch's comments with `node scripts/comments.ts --list <path>...`.

Done when: the batch's paths are fixed and listed.

## 2. Classify every comment

Read each file of the batch in full: a comment's kind depends on the code around it. Put each comment in exactly one kind:

- **Tautology**: it restates what the name, the type, the code or a test name already says.
- **Stale**: it names code, files, behaviour or numbers that no longer match the repo. Check with `grep` before calling it stale.
- **Excuse**: it justifies a shortcut so the shortcut can stay: a swallowed error, a duplicated workaround, a string-built shell command, "no external input", "for now", a `catch {}` with a reason. Look for the same shortcut elsewhere; the comment is how it spread.
- **Decision record**: it records a non-obvious choice and why: a constraint the code cannot show, a rejected alternative, an incident, an issue's decision (`#N 決定 M`).

A comment mixing kinds takes the kind that asks the most work (excuse, then decision record), and its other parts are handled too.

Write the result as a table: `path:line`, kind, action (ADR number, issue number, or "delete"). It goes in the PR body.

Done when: every listed comment has a row.

## 3. Act on each kind

- **Config files**:
  - A comment in `.dev.vars.example` that shows a key to set (`# ACCESS_AUD=…`) is a decision record. The steps it stands for go in `docs/agents/browser-verification.md` (local run) or `docs/agents/cloudflare-cli.md` (deploy).
  - A `#` after a space inside a YAML value is a comment too: `name: Check Closes #<issue>` names the step `Check Closes`. Deleting it leaves the value as YAML already reads it.
  - A `#` line inside a YAML block scalar that is not a script (`body: |` with Markdown) is content, not a comment. Leave it out of `--delete` and fix the scanner first.
  - D1 tracks applied migrations by file name only (`d1_migrations` has `id`, `name`, `applied_at`). Deleting a comment in an applied migration changes nothing in the database.
- **Decision record**: first look in `docs/adr/` and `docs/agents/`. When a doc already records the decision, add only the missing "why" there or in an ADR. Otherwise write it into an ADR with the `domain-modeling` skill's format, in zh-TW by the `ste-zht` sentence rules. Group one area's decisions into one ADR per topic, not one ADR per comment. Every fact comes from the comment, the code or the cited issue.
- **Excuse**: open one issue per shortcut with `gh issue create --label needs-triage` (format in `docs/agents/issue-tracker.md`). The issue lists every site of the shortcut, the fix, `會改的區域`, and acceptance criteria. The code stays as it is in this PR.
- **Tautology, stale**: no action besides the delete.

Done when: every decision row names its ADR and every excuse row names its issue.

## 4. Delete and lower the ratchet

1. `node scripts/comments.ts --delete <path>...` deletes every comment in the batch. It keeps the directives in `DIRECTIVES` (`scripts/comments.ts`); a new kind of directive goes into that list first.
2. Check the changed files still parse: `gofmt -w` on Go, `bash -n` on shell. For YAML, read each changed workflow: a deleted `#` line inside a `run: |` block leaves the script's other lines as they were.
3. Read the diff. Fix what the delete left behind: an empty `catch {}` block on several lines, a blank line before `}`, an empty `{ }` block.
4. `node scripts/comments.ts --update` removes the deleted comments from the baseline. It never adds one.
5. `pnpm check` is green.

Done when: `node scripts/comments.ts --list <path>...` prints nothing and `pnpm check` passes.

## 5. Report

The PR body (`pr` skill) has the classification table, the count per kind, the new ADRs and issues, the comments left in the baseline, and the lines deleted. Put the PR number into the new issues' 背景 line.
