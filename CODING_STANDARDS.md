# Coding standards

Read this when reviewing. It holds only the rules that need judgement and that tools cannot catch; types, tests and the `Closes #N` in a PR body are checked by CI. Terms follow `GLOSSARY.md`; screen rules are in `DESIGN.md`.

## Go rules package (`rules/`)

- **Identifiers use the current `GLOSSARY.md` terms**: 主類別 `Category`, 子類別 `Subcategory`, 店家 `Merchant`, 開帳日 `OpeningDate`, 分錄 `Posting`, 付款帳戶 `PaymentAccount`.
- **The commit shape follows its example**: a PR that changes the shape of `Ledger.Assemble` output updates `api-examples/commit-request.json` too.
- **Postings sum to zero**: when an amount is rounded, both sides of a transaction take the same absolute value (`TestEstimateRoundsBothSidesOfAHalfTheSameWay`). Round once and negate; rounding each side by itself breaks the sum at a half.

## Worker (`api/`)

- **No business rules**: the Worker does only Access verification, the ledger version check, format checks and SQL reads and writes (`SUM` and `GROUP BY` are fine: the Worker sums the monthly summary from postings in the commit batch, ADR-0010). Whether a value obeys a rule (transaction kinds, payment methods, postings sum to zero, fx cost) belongs to the Go rules package (ADR-0008). A check that needs `GLOSSARY.md` to explain it is a rule, not a format check.
- **Format checks reject, never drop**: a row with an unknown field or a `rows` key with an unknown table is a 400. Silently ignoring it would lose data the APP thinks it wrote. Foreign keys, `UNIQUE` and `NOT NULL` are left to D1; `writeCommit` turns a `SQLITE_CONSTRAINT` failure into a 400.
- **One commit is one `db.batch()`**: the ledger version guard is the first statement and the version bump the last, so a stale commit writes nothing. Never read a value before the batch and write based on it. One exception: the commit's transaction dates before the write, which pick the months to rebuild, are read in the same read as the ledger version; a version different from the commit's is a 409, so the batch's own guard proves nothing changed in between (ADR-0010).
- **Migrations are additive** (#146 decision 7): new tables and columns only. Avoid `CHECK` constraints that list values a rule may change (kinds, payment methods): SQLite cannot alter them without rebuilding the table.
- **Responses follow their examples**: a PR that changes a request or response shape updates its file in `api-examples/` too.
- **API version** (#243): the APPs send `Kuramai-Api-Version: <syncer.APIVersion>`; below `MIN_API_VERSION` (`api/src/api-version.ts`) the Worker answers 426 `UPDATE_REQUIRED`.
  - Change the Worker by adding only: a new field or endpoint keeps every APP working and needs no version change.
  - To break the format: ① raise `syncer.APIVersion` and make the APP speak both formats, ② publish the APPs (「正式」 tag) and wait until the user has updated each device, ③ then raise `MIN_API_VERSION` and deploy the Worker. The Worker first breaks every APP not yet updated.

## APP screen state (`screen/`)

- **One type with an explicit state for data being sent**: data that goes through sending, failed and sent is one type with a state field, kept apart from the form (e.g. `Outgoing` in `screen/outbox.go`). The form edits a copy.

## Transaction fields

- **A new field goes the whole way**: a field added to a `rules.Entry` gets a non-default value in every case of `TestEveryKindOfTransactionDecodesToTheEntrySent` (`rules/input_test.go`) whose kind has it; that test checks the sent input decodes back to itself (ADR-0013). The field also goes into the audit snapshot (`expenseSnapshot` and its siblings in `rules/entry.go`).
- **A field only some transactions have** (e.g. `toAmount`, `homeAmount`) stays out of the audit snapshot when it has no value (`transferSnapshot` in `rules/entry.go`, `withHomeAmount` in `rules/stored.go`), so other transactions' audit rows gain no field.

## Comments and docs

- **Local start-up follows the docs**: a change to what `pnpm api:dev` needs (a new env variable, `api/.dev.vars`, a migration, a port) updates "Local run" in `docs/agents/cloudflare-cli.md` in the same PR.
- **`#N` is a GitHub issue or PR number**, not the number in front of an issue title. The "14：" in a title is the spec's work order and is often 1–2 off the number (e.g. #15 is titled 「14：外幣現金和兌換」). Before writing `#N`, check the title with `gh issue view N`.
- **No comments**: code and config files carry none. Config files include YAML, shell scripts, SQL migrations, JSON, `.strings` and `.gitignore`; the full list is `SCANNERS` in `scripts/comments.ts`. Generated files (`pnpm-lock.yaml`) are not checked. Identifiers say what the code does. The `comments` step of `pnpm check` (`scripts/comments.ts`) blocks new comments.
  - Old comments go through a ratchet: `scripts/comment-baseline.json` holds the hash of each existing comment. A new or rewritten comment is not in it and fails the check. The baseline only shrinks. One exception: when `SCANNERS` gains a file kind, the same PR adds those files' existing comments to the baseline and leaves the other entries as they are. Deleting comments follows the `/delete-comment` skill.
  - What would have been a comment goes by its kind (the kinds are defined in `/delete-comment` step 2):
    - **Decision record** that is hard to reverse, surprising without context, and the result of a real trade-off (all 3, as in `domain-modeling`): an ADR.
    - **Decision record** that fails any of the 3: add it to an existing doc in `docs/adr/` or `docs/agents/` when one covers it; else a constraint becomes a test and its name; else it goes in the PR body.
    - **Excuse**: 1 issue to remove the shortcut.
    - **Tautology** and **Stale**: nowhere.
  - Directives read by compilers and tools are not comments; the list is `DIRECTIVES` in `scripts/comments.ts`.
- **Agent docs stay small**: the agent docs are `AGENTS.md`, `CODING_STANDARDS.md`, `docs/agents/*.md` and `.github/runner/README.md` (`isAgentDoc` in `scripts/doc-sizes.ts`). Before adding a line to one, put the content in the first place in this table that fits:

  | Content | Where it goes |
  |---|---|
  | A decision that meets the 3 ADR conditions under "No comments", and why | ADR (`docs/adr/`) |
  | Behaviour and constraints | Tests and test names |
  | What the code shows | The code, `go doc` |
  | General usage a Cloudflare skill or the Cloudflare MCP covers | Nowhere; point to that skill |
  | What happened, measured numbers | The PR body or the issue. The rule itself stays, with at most 1 issue number |
  | Steps needed only in rare cases | A separate file, with a line in the `AGENTS.md` index saying when to read it |
  | The project's own resources, scripts, rules and bans, and traps agents hit here that no Cloudflare skill or MCP covers | The agent doc |

  - Sizes go through a ratchet: `scripts/doc-size-baseline.json` holds each agent doc's size in bytes, and the `doc sizes` step of `pnpm check` (`scripts/doc-sizes.ts`) compares them. A smaller doc lowers its entry in the same PR.
  - An entry goes up, or a new doc gets an entry, only in a PR whose body says why the new content fits none of the other rows of the table.
  - The 24,000-byte limit on `AGENTS.md` holds whatever its entry says.
