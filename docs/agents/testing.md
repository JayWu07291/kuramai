# Testing

Where tests go and what makes one worth keeping. The `tdd` skill runs the red → green loop; this doc names the seams it may test at in this repo.

## Good tests

1. **Behaviour through the seam.** Call the seam's public API. Internal functions and the shape of the SQL stay untested.
2. **One rule per test.** The test name is that rule as one sentence in `GLOSSARY.md` terms, e.g. `TestNewTWDExpensePostingsSumToZero`. Go table-driven tests only when one rule has several inputs; each case name is still a rule.
3. **Red before green**, one cycle at a time. The Go rules package is always test-first. The new Worker writes its seam 2 test before the code.

## Seams

| Seam | Where and how | Fakes |
|---|---|---|
| 1: Go rules package (`rules/`) | `go test`, calling the package's exported functions. `rules.Ledger` is the main entry: assemble, then apply (see Ledger). | None. Today's date, rates and the ledger are arguments. |
| 2: new Worker HTTP API | `api/test/*.test.ts`: Vitest with `@cloudflare/vitest-plugin`, requests through `SELF.fetch`, a real local D1 with `api/migrations`. Check D1's state through the read endpoints, not by querying tables; set up the ledger in `api/test/ledger.ts`: `resetLedger` re-runs the default-categories migration and writes the payment accounts through a commit. Write rows the commit cannot write yet directly there. | The Access verifier. The Worker does not forward rates (see Rate source). |
| 3: the APPs' shared packages: sync package, login package (`auth/`) | `go test`. See Sync loop and Login. | A fake API that returns only the files in `api-examples/`; a fake Access built on `httptest` (`auth/fake_access_test.go`); Secrets in memory. |
| 4: Windows-only Go packages | `go test` on Linux (CI is ubuntu). From stage 3 on. | Windows-only parts sit behind interfaces and are swapped for fakes. A seam 4 package imports neither the Windows API nor MyGO screens (#147 decision 3). |

**Screen behaviour** is not a seam: test it with MyGO's `ui.NewTester` in `go test` (MyGO's `docs/ui/testing.md`), e.g. `app/ios/accounts_test.go`, which renders the screen state read from a fake Worker serving `api-examples/`. Set `screen.App` directly instead of clicking through background work: `app.background` runs nothing without a window. It runs in `pnpm check` on ubuntu, on unpatched MyGO: the local patch applies only in the iOS build, which runs the patch's own tests (`docs/agents/mygo.md`).

**Login (seam 3)**: `auth.Client` against the fake Access: one test per rule (callback `state`, PKCE S256 only, 1 refresh after a 401 then resend, rejected refresh → `auth.ErrLoginRequired`, Access unreachable keeps the login, logout). A fresh `auth.Client` on the same `memSecrets` is a reopened app. The fake's `browser.visit` follows the authorize URL and returns the callback URL Access redirects to.

**Ledger (seam 1)**: `rules.Ledger` is the in-memory ledger: settings, one set of transactions by id, the ledger version, and which currencies and accounts are complete. The caller fills it with `NewLedger` and `WithTransactions` / `WithCurrency` / `WithAccount`, each carrying the read's ledger version. `Ledger.Assemble` turns changes into a commit and leaves the ledger as it was; `Ledger.Apply(commit, version)` puts a 200's commit into a new ledger with no calculation. Edits and deletes carry only the tx id, the new entry and the version seen when queued (`SeenVersion`); the old content comes from the ledger. The only queries are `BookBalance` and `FxCost`. A new transaction carries `CreatedAt`, the time the user pressed save; `Assemble` rejects a zero one. Amounts are integers end to end (#211): market rates (`rules.Rates`) and posting `fx_rate` are TWD per 1 foreign unit × 10^8 (`rules.RateScale`), and `rules/` has no `float64`.

- **Test style**: a scenario. Send the earlier transactions with the helpers in `rules/fixtures_test.go` (`send`, `sendInput`; `fxSend` in `rules/fx_test.go` moves the clock 1 minute per commit), then assert. These helpers stamp a new transaction without `CreatedAt` with the commit's `Now` (`savedAt`), so same-day transactions in one commit sort by id; a test that needs another same-day order sets `CreatedAt` itself. Amount rules check the ledger (`Ledger.Transaction`, test-only in `rules/export_test.go`, or the two queries); "what was sent" rules (targets, cascaded transactions, audit log) check the commit. Expected errors call `assemble`, which skips the apply. Read examples from `api-examples/` go in through the `With` methods; every other earlier transaction is sent.
- **Errors**: `Assemble` returns 4 typed errors; everything else is an `*InputError` or a program error.

  | Error | Meaning | Caller's action |
  |---|---|---|
  | `*MissingError` | The ledger lacks content the assembly needs | Read every listed item, assemble again |
  | `*ConflictError` | The target's version differs from `SeenVersion` (edited or deleted on another device) | The queued item becomes a conflict |
  | `*LedgerVersionError` | A read put into the ledger has another ledger version (returned by the `With` methods) | Drop the ledger, read everything again |
  | `*DuplicateError` | One transaction appears twice in one commit | Program error, stop |

- **Replay**: `rules.Replay(version, settings, txs)` rebuilds a ledger from the transactions' inputs alone; `rules.Diff(a, b)` lists the transactions whose results differ (row result fields, `pending_fill`, postings without `fx_rate`). `Assemble` replays only the currencies and cash accounts its targets touch, then diffs: the differing transactions are the cascades (ADR-0013).
- **Property tests** in `rules/replay_test.go` guard that assemble-then-apply equals replay: (1) any run of new, edit and delete changes, assembled and applied one by one, ends at the ledger `Replay` gives; (2) adding the same transactions in any order gives the same ledger. The generator includes cash counts (#210); for them both properties also check that the last count of each day equals the book balance at that day's end (`BookBalance`, not the account balance). Property 1 also adds or edits a JPY account's opening balance later (#225), so earlier transactions can fall before an opening date; the count check skips counts before the account's opening date. Both properties also check the pool invariants of ADR-0011 for each day (`assertPoolInvariants`; property 1 after every applied commit, property 2 at the end): `FxCost` is never negative, and its balance equals the sum of the JPY accounts' balances (0 when the sum is negative), less pending foreign inflows. Exception: a same-currency transfer from before the sending account's opening date is outside the pool until an inflow source rewrites it. One with a non-pending inflow source after it by that day's end is in the pool; for the others, the balance has to equal the sum less some subset of them (`mayWait`), because which ones still wait depends on the replay order. Property 1 has JPY rates on odd days only and reports every other rate unavailable, so a commit whose cascade needs a missing rate is skipped like an input error; property 2 has a rate every day, because with missing rates the order of adds can make a later add fail on a required rate. The generator uses only the standard library and the fixed seeds in `propertySeeds`, and every failure prints its seed. A ticket that adds a rule extends the generator (`gen`) with it, so both properties cover it.
- **Missing items**, one round at a time, each round listing every item it can determine: round 1 is `MissingTransaction` (an edit, delete or fill target not in the ledger; read it by id), round 2 is `MissingCurrency` (the target sits on a foreign account of that currency before or after the change; read the currency), `MissingAccount` (the target touches that cash account before or after the change; read the account) and the market rates the targets need, round 3 is the market rates the cascades need. A currency or account with no transactions is put in with 0 transactions, which marks it complete.
- **Market rate** (ADR-0012): each transaction's input JSON carries `marketRate` (× 10^8, or null), and replay uses only that value. The caller's `rules.Rates` is used for a new transaction, an edit that changes the date or currency, a fill, and a cascade that had an amount and now needs a rate its input lacks; otherwise the input wins, so a newer rate never changes a stored one. A `MissingMarketRate` item is `ID` = currency, `Date`, and `Required`: required for fills and cascades, optional for new and re-dated transactions. The caller reports a rate it cannot get in `Rates.Unavailable`: a required one fails with `CodeMarketRateUnavailable`; an optional one leaves the input null and the transaction pending fill if its amount needs the rate. Test helpers: `sendInput`, `assemble` and `assembleRequest` (via `assembleOptional`) report optional rate items unavailable and assemble again, like a caller without those rates; a test of the raw missing list calls `Ledger.Assemble` itself. Estimate postings' `fx_rate` is home amount ÷ original amount, like every other posting.

**Table descriptors**: `api/test/tables.test.ts` is the one seam 2 test that reads D1's structure instead of going through an endpoint. It applies every migration, reads each table's columns with `PRAGMA table_info`, and compares them with the descriptors in `api/src/tables.ts`. It also fails when a D1 table is neither described nor in `NOT_WRITTEN_BY_COMMIT`. A new column changes the descriptor and a migration; this test catches a migration without its descriptor change, and the reverse.

**Transaction input**: each transaction row carries its input as JSON in `input`, and `pending_fill` (ADR-0013). Editing decodes the stored input with `rules.Decode`, never the postings. Seam 1 tests send a transaction before editing it, so its input is always there. A seam 2 test that writes rows by hand gives each row an input matching its contents.

**Monthly summary**: the Worker sums it from postings (ADR-0010), so a seam 2 test that changes postings checks the invariant, not hand-written cells: `expectSummaryIsSumOfPostings` in `api/test/summary.ts` compares `GET /monthly-summary` with the postings from `GET /transactions` for each month. Seam 1 has no monthly summary. `monthly_summary` is in `NOT_WRITTEN_BY_COMMIT`: requests never carry it.

**Seed data**: `api/test/seed.test.ts` sends every commit from `go run ./cmd/seed` (today fixed at 2026-11-12) to the Worker in order, on a new ledger (`emptyLedger` in `api/test/ledger.ts`): each answers 200, and the final ledger version equals the commit count. The test runs in workerd and cannot run commands, so `api/vitest.config.ts` runs `go run ./cmd/seed` in Node and passes the JSON through Vitest's `provide` (`inject("seedCommits")`). Running the api tests therefore needs Go. A change to a table descriptor or the validation that the seed breaks fails here. The seed's own rules (one commit per week, edits, deletes, cascades) are tested in `seed/seed_test.go`.

**Access service token**: `api/test/access.test.ts` covers a JWT without `email`: it passes only when `common_name` equals `ACCESS_SERVICE_CLIENT_ID` (set in `api/vitest.config.ts`), and is always 403 when that secret is unset (the verifier is called with an `env` copy without it).

**JSON examples** in `api-examples/` are the contract between seams 1, 2 and 3: seam 1 checks `Ledger.Assemble` output against the request example's shape, seam 2 posts the request example and checks responses against the response examples, seam 3's fake API serves them. `balances-200.json` includes `cash-jpy`, the account `commit-request-fx.json` creates, so a fake serving the payment accounts appends that file's `rows.payment_accounts` (`app/ios/accounts_test.go`, `fakeWorker`). A change to a request or response shape changes its example in the same PR.

**Sync loop (seam 3)**: the sync package asks the rules package what to read instead of knowing the read rules itself. For each queued item: assemble on the ledger; on `*MissingError` read every listed item (`GET /transactions-by-id` for transactions, `GET /fx-transactions` for a currency, `GET /account-transactions` for an account), put each read in, and assemble again; on a 200 apply the commit with the response's ledger version. After a 409 the commit is not applied: drop the ledger (its version is stale), read again, and assemble the same queued item again. Its `SeenVersion` stays as queued, so a target changed on another device now returns `*ConflictError`. A deleted target comes back from the by-id read with `deleted_at` and a new version: a conflict, not a missing item. Seam 3 tests this loop against the fake API.

## Rate source

The APPs fetch market rates straight from fawazahmed0 currency-api, the source the old Worker used. The Worker has no rate endpoint. Checked in #163 (2026-11-12) with `curl`, no `Origin`, default User-Agent: both URLs return 200 JSON with `Access-Control-Allow-Origin: *`, no API key. The README lists "No Rate limits" and asks clients to fall back to the second URL.

- What to fetch: the `MissingMarketRate` items of a `*MissingError`, each a (currency, transaction date). A rate it cannot get goes into `rules.Rates.Unavailable`, never into `Market` as a guess; `latest` stands in only under the rules below.
- URLs: `https://cdn.jsdelivr.net/npm/@fawazahmed0/currency-api@<tag>/v1/currencies/<code>.min.json`, then `https://<tag>.currency-api.pages.dev/v1/currencies/<code>.min.json`. `<tag>` is `YYYY-MM-DD` or `latest`; `<code>` is lower case. The rate is `body[<code>].twd`, a JSON float; the sync package converts it to `rules.RateScale` units (× 10^8, rounded) before it enters `rules.Rates`.
- Rules the sync package (seam 3) keeps from the old `worker/test/currency-api.test.ts`, deleted in #163:
  - A past transaction date uses that day's snapshot. Today, a future date, or a date where both URLs return 404 (before 2024-03, or not yet published) uses `latest`.
  - The first URL failing tries the second one.
  - That day's snapshot failing with anything other than 404 is an error. Do not substitute `latest`; retry later.
  - A response without `twd` is an error.
- Seam 3 fakes the rate source. Seams 1 and 2 never call it: seam 1 takes rates as arguments (`rules.Rates`).

**Hook tests** (`.claude/hooks/`) are not a seam: Vitest, input is the command text, output is allow or `"ask"`.

## Old seams

The **old seams** test the old code and stay until the switch to the new APPs, then go with it:

- **Old Worker HTTP API**: `worker/test/*.test.ts`, requests through `SELF.fetch` against a real local D1 with `worker/migrations`, the FX source and the Access verifier faked.
- **PWA sync module**: `web/src/sync/sync.test.ts` and the other `web/src/*.test.ts`, with `fake-indexeddb`.

Leave old test files unchanged, except where the map in the PR for #155 says to delete one. A ticket that ports a rule writes the new test at seam 1 or 2 and keeps the old one running. The file-by-file map of where each old test goes is in the PR for #155.
