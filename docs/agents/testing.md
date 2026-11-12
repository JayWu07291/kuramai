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
| 2: new Worker HTTP API | `api/test/*.test.ts`: Vitest with `@cloudflare/vitest-plugin`, requests through `SELF.fetch`, a real local D1 with `api/migrations`. Check D1's state through the read endpoints, not by querying tables; set up the ledger in `api/test/ledger.ts`: `resetLedger` re-runs the default-categories migration and writes the payment accounts through a commit. Write rows the commit cannot write yet directly there. | The Access verifier; the upstream rate source, if the Worker forwards rates. |
| 3: the APPs' shared sync package | `go test`. From stage 2 on. | A fake API that returns only the files in `api-examples/`. |
| 4: Windows-only Go packages | `go test` on Linux (CI is ubuntu). From stage 3 on. | Windows-only parts sit behind interfaces and are swapped for fakes. A seam 4 package imports neither the Windows API nor MyGO screens (#147 decision 3). |

**JSON examples** in `api-examples/` are the contract between seams 1, 2 and 3: seam 1 checks `AssembleCommit` output against the request example's shape, seam 2 posts the request example and checks responses against the response examples, seam 3's fake API serves them. A change to a request or response shape changes its example in the same PR.

**Hook tests** (`.claude/hooks/`) are not a seam: Vitest, input is the command text, output is allow or `"ask"`.

## Old seams

The **old seams** test the old code and stay until the switch to the new APPs, then go with it:

- **Old Worker HTTP API**: `worker/test/*.test.ts`, requests through `SELF.fetch` against a real local D1 with `worker/migrations`, the FX source and the Access verifier faked.
- **PWA sync module**: `web/src/sync/sync.test.ts` and the other `web/src/*.test.ts`, with `fake-indexeddb`.

Leave old test files unchanged. A ticket that ports a rule writes the new test at seam 1 or 2 and keeps the old one running. The file-by-file map of where each old test goes is in the PR for #155.
