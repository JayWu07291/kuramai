# Testing

Where tests go and what makes one worth keeping. The `tdd` skill runs the red → green loop; this doc names the seams it may test at in this repo. What each feature's tests cover is in the tests themselves: read the package's `*_test.go` or `api/test/*.test.ts` next to the code you change.

## Good tests

1. **Behaviour through the seam.** Call the seam's public API. Internal functions and the shape of the SQL stay untested.
2. **One rule per test.** The test name is that rule as one sentence in `GLOSSARY.md` terms, e.g. `TestNewTWDExpensePostingsSumToZero`. Go table-driven tests only when one rule has several inputs; each case name is still a rule.
3. **Red before green**, one cycle at a time. The Go rules package is always test-first. The Worker writes its seam 2 test before the code.

## Seams

| Seam | Where and how | Fakes |
|---|---|---|
| 1: Go rules package (`rules/`) | `go test`, calling the package's exported functions. `rules.Ledger` is the main entry: assemble, then apply. | None. Today's date, rates and the ledger are arguments. |
| 2: Worker HTTP API (`api/`) | `api/test/*.test.ts`: Vitest with `@cloudflare/vitest-plugin`, requests through `SELF.fetch`, a real local D1 with `api/migrations`. Check D1's state through the read endpoints, not by querying tables. | The Access verifier. |
| 3: the APPs' shared packages: sync package (`syncer/`), login package (`auth/`) | `go test`. | Sync package: a fake API that returns only the files in `api-examples/` (`syncer/fake_api_test.go`), a fake rate source (`syncer/fake_rates_test.go`), a fake clock (`syncer.Config.Now`, and `Sleep` for the backoff), real files in `t.TempDir()`; the rules package is real. Login package: a fake Access on `httptest` (`auth/fake_access_test.go`), Secrets in memory. |
| 4: Windows-only Go packages | `go test` on Linux. | Windows-only parts sit behind interfaces and are swapped for fakes. A seam 4 package imports neither the Windows API nor MyGO screens. |
| 5: screen state (`screen/`) | `go test ./screen`, calling `screen.App` and `screen.Entry`, with a real `syncer.Sync` reading from the shared fake Worker (helpers in `screen/fixtures_test.go`). Imports neither MyGO nor `app/` (`screen/imports_test.go`). | `fakeworker.New` (`internal/fakeworker`): the read endpoints from `api-examples/`. `screen` and `app/ios` tests both use it; only test files import it. |

### Seam 1: rules package

- **Scenario style**: send the earlier transactions with the helpers in `rules/fixtures_test.go` (`send`, `sendInput`; `fxSend` in `rules/fx_test.go`), then assert. Amount rules check the ledger (`Ledger.Transaction`, `BookBalance`, `FxCost`); "what was sent" rules (targets, cascades, audit log) check the commit. Expected errors call `assemble`, which skips the apply. Read examples from `api-examples/` go in through the `With` methods; every other earlier transaction is sent.
- **Amounts** are `int64` in thousandths (ADR-0030). Seam 1 tests write `290 * twd` or `1000 * yen`; the other Go tests write `180_000`. Rates are written as `0.29`, a derived rate as `341_413.0 / 10_505`.
- **Property tests** (`rules/replay_test.go`) guard that assemble-then-apply equals replay. A ticket that adds a rule extends the generator (`gen`) with it, so both properties cover it. Every failure prints its seed.
- **Market rates** in tests: `sendInput`, `assemble` and `assembleRequest` report optional rate items unavailable and assemble again; a test of the raw missing list calls `Ledger.Assemble` itself.

### Seam 2: Worker

- Set up the ledger with `api/test/ledger.ts` (`resetLedger`, `emptyLedger`). A test that writes rows by hand gives each row an input matching its contents.
- A test that changes postings checks the monthly summary with `expectSummaryIsSumOfPostings` (`api/test/summary.ts`), not hand-written cells.
- `api/test/tables.test.ts` compares D1's columns with the descriptors in `api/src/tables.ts`: a new column changes the descriptor and a migration together.
- `api/test/seed.test.ts` sends the seed from `go run ./cmd/seed`, run by `api/vitest.config.ts` in Node, so the api tests need Go. `api/vitest.config.ts` blanks every variable of the local `api/.dev.vars`, so results never depend on a developer's file.
- `SELF.fetch` always runs with the test bindings. Test a binding the bindings blank (`ACCESS_DEV_BYPASS`) through `app.request` from `api/src/index.ts` with an `env` copy.

### Seams 3 and 5: sync package and screen state

- **Fake API** (`syncer/fake_api_test.go`): it replaces each example's `ledgerVersion` with its own `version`. `setVersion` plays a commit from another device, `onRequest` one that lands in the middle of a read, `takePaths` lists the endpoints read, `breakEndpoint` makes one answer 500, `answer` queues answers to `POST /api/commit` (`stale`, `updateRequired`, `status`), `takeCommits` returns what was sent, `serveByIDFrom` serves another by-id example. Staleness is checked by which endpoints are read again, never by the files' contents. It fails any request without `Kuramai-Api-Version`.
- **Fake rate source**: `fakeRates` serves `Config.RateURLs`, answering 404 to anything not set with `on`; `hang` plays a URL that never answers. The `screen` tests point `RateURLs` at an unused port, so a test never reaches the real source.
- A new `syncer.Sync` on the same directory, or a fresh `auth.Client` on the same `memSecrets`, is a reopened app.
- Transactions no example has are JSON literals or `rules` literals put into `syncer.Month` or `syncer.Accounts`. A test that edits a transaction assembles its full input with the rules package (`stored` in each `edit_test.go`).

### Screen state and layout

- Test what a screen holds and does (its data, what a tap changes, what is sent) at seam 5 in `screen`. Test the layout with MyGO's `ui.NewTester` in `app/ios` (MyGO's `docs/ui/testing.md`): whether a component is shown and whether a button can be tapped. A test that checks both is 2 tests, one in each place.
- Screen tests drive the state through its API, never by tapping: a tap in the layout is one call (`Entry.ChooseAccount`, `App.OpenTransaction`). Read the result from the state (`Home.Content`, `Accounts.Content`, `Failed()`, `Entry`).
- A screen test passes each send or read result in itself (`entrySent`, `App.ChangeSent`, `sendQueue`), as the app does on the main thread.
- A layout test checks only what the view draws and which call a tap reaches, never a value the state calculates. It sets up its start state directly where it can, otherwise through the state API.
- A new screen has 1 long-list test, which checks that the buttons outside the list and the tab bar can still be tapped (e.g. `TestALongListLeavesTheTabsInReach`).
- Icons are not in the accessibility tree: check them by the frame's pixels (`drawnLeftOf`).
- The `ui.NewTester` tests run in `pnpm check` on unpatched MyGO: they must not depend on the local patch (`docs/agents/mygo-patch.md`).

## JSON examples

`api-examples/` is the contract between seams 1, 2 and 3: seam 1 checks `Ledger.Assemble` output against the request example's shape, seam 2 posts the request example and checks responses against the response examples, seam 3's fake API serves them. A change to a request or response shape changes its example in the same PR.

## Other tests

- **Guard hook** (`test/cloudflare-guard*.test.ts`, `docs/agents/guard-hook.md`) is not a seam: Vitest, input is the command text, output is the decision. Every rule change gets a case in `test/cloudflare-guard.test.ts`; a command both agents must judge goes into the shared list in `test/cloudflare-guard-adapters.test.ts`.
- **Scripts** (`scripts/`) are tested in `test/*.test.ts`.
