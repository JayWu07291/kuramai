# Testing

Where tests go and what makes one worth keeping. The `tdd` skill runs the red → green loop; this doc names the seams it may test at in this repo.

## Good tests

1. **Behaviour through the seam.** Call the seam's public API. Internal functions and the shape of the SQL stay untested.
2. **One rule per test.** The test name is that rule as one sentence in `GLOSSARY.md` terms, e.g. `TestNewTWDExpensePostingsSumToZero`. Go table-driven tests only when one rule has several inputs; each case name is still a rule.
3. **Red before green**, one cycle at a time. The Go rules package is always test-first. The new Worker writes its seam 2 test before the code.

## Seams

| Seam | Where and how | Fakes |
|---|---|---|
| 1: Go rules package (`rules/`) | `go test`, calling the package's exported functions. `rules.AssembleCommit` is the main entry: test through it where possible. | None. Today's date, rates and history are arguments. |
| 2: new Worker HTTP API | `api/test/*.test.ts`: Vitest with `@cloudflare/vitest-plugin`, requests through `SELF.fetch`, a real local D1 with `api/migrations`. Check D1's state through the read endpoints, not by querying tables; set up the ledger in `api/test/ledger.ts`: `resetLedger` re-runs the default-categories migration and writes the payment accounts through a commit. Write rows the commit cannot write yet directly there. | The Access verifier. The Worker does not forward rates (see Rate source). |
| 3: the APPs' shared sync package | `go test`. From stage 2 on. | A fake API that returns only the files in `api-examples/`. |
| 4: Windows-only Go packages | `go test` on Linux (CI is ubuntu). From stage 3 on. | Windows-only parts sit behind interfaces and are swapped for fakes. A seam 4 package imports neither the Windows API nor MyGO screens (#147 decision 3). |

**Table descriptors**: `api/test/tables.test.ts` is the one seam 2 test that reads D1's structure instead of going through an endpoint. It applies every migration, reads each table's columns with `PRAGMA table_info`, and compares them with the descriptors in `api/src/tables.ts`. It also fails when a D1 table is neither described nor in `NOT_WRITTEN_BY_COMMIT`. A new column changes the descriptor and a migration; this test catches a migration without its descriptor change, and the reverse.

**Transaction input**: each transaction row carries its input as JSON in `input`, and `pending_fill` (ADR-0013). Editing decodes the stored input with `rules.Decode`, never the postings. A seam 1 test that writes a stored transaction by hand and edits it sets `Input: rules.InputOf(entry)` (`rules/export_test.go`, test-only); without it the edit fails with a decode error. A seam 2 test that writes rows by hand gives each row an input matching its contents.

**Monthly summary**: the Worker sums it from postings (ADR-0010), so a seam 2 test that changes postings checks the invariant, not hand-written cells: `expectSummaryIsSumOfPostings` in `api/test/summary.ts` compares `GET /monthly-summary` with the postings from `GET /transactions` for each month. Seam 1 has no monthly summary. `monthly_summary` is in `NOT_WRITTEN_BY_COMMIT`: requests never carry it.

**JSON examples** in `api-examples/` are the contract between seams 1, 2 and 3: seam 1 checks `AssembleCommit` output against the request example's shape, seam 2 posts the request example and checks responses against the response examples, seam 3's fake API serves them. A change to a request or response shape changes its example in the same PR.

## Rate source

The APPs fetch market rates straight from fawazahmed0 currency-api, the source the old Worker used. The Worker has no rate endpoint. Checked in #163 (2026-11-12) with `curl`, no `Origin`, default User-Agent: both URLs return 200 JSON with `Access-Control-Allow-Origin: *`, no API key. The README lists "No Rate limits" and asks clients to fall back to the second URL.

- URLs: `https://cdn.jsdelivr.net/npm/@fawazahmed0/currency-api@<tag>/v1/currencies/<code>.min.json`, then `https://<tag>.currency-api.pages.dev/v1/currencies/<code>.min.json`. `<tag>` is `YYYY-MM-DD` or `latest`; `<code>` is lower case. The rate is `body[<code>].twd`.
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
