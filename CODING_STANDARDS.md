# Coding standards

Read this when reviewing. It holds only judgment calls that CI, lint and tests cannot catch. Terms follow `GLOSSARY.md`.

## Go rules package (`rules/`)
- **Identifiers use current `GLOSSARY.md` terms**: 主類別 `Category`, 子類別 `Subcategory`, 店家 `Merchant`, 開帳日 `OpeningDate`, 付款帳戶 `PaymentAccount`.

## iPhone UI (`app/ios/`)
- **Every view matches `DESIGN.md`**: layout, sizes, radii, color roles, labels, and whether it is a pushed page, a sheet or a dialog.
- **Every swap of a page, tab, kind or month moves** as a row of `DESIGN.md`'s motion table says. A swap no row covers goes in the PR body for the user to decide.

## Guard hook (`cmd/cloudflare-guard/`)
- **Follow ADR-0019's accident-prevention boundary**: judge changes against accidental mutations and false positives on unrelated commands carrying repo paths, not adversarial shell obfuscation.

## CLI protocol and sync (`cliproto/`, `cmd/kuramai/`, `sync/`)
- **Irreversible steps before failure**: when a cloud upload or local DB swap succeeded and a later step fails, report `partial` (exit `5`), preserve the uploaded `seq`, recovery key and divergence details, and never print text claiming the upload did not happen.
- **Uniform external error contracts**: keep every external JSON response type in `cliproto/`, and validate every external error object (`error`, `sync.error`, command-level `data.*_error`) the same way.

## Cross-platform
- **Check both iPhone and Windows PC**: whenever a change or decision touches local files, paths, encryption, concurrency, backup, or test/prod isolation, verify both platforms.

## Docs and issues
- **Review the current diff, not pushed commit history**: review the working tree diff and unpushed commits. A pushed commit message is never a blocking violation, because rewriting it requires a force-push.
- **`#N` is a TanStack Source issue or PR number**, never the leading order number in an issue title. Check with `src pr view N` (falling back to `src issue view N`) when not already provided in the review brief and network is available.
- **When a rule would be written as a doc**: prefer a lint check, type or test first. Record hard-to-reverse, non-obvious trade-offs as an ADR in `docs/adr/`; otherwise put behaviour in test names or the PR body.
