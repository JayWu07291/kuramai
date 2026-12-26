# Coding standards

Read this when reviewing. It holds only judgment calls that CI, lint and tests cannot catch. Terms follow `GLOSSARY.md`.

## Go rules package (`rules/`)
- **Identifiers use current `GLOSSARY.md` terms**: 主類別 `Category`, 子類別 `Subcategory`, 店家 `Merchant`, 開帳日 `OpeningDate`, 付款帳戶 `PaymentAccount`.

## iPhone UI (`app/ios/`)
- **Every view matches `DESIGN.md`**: layout, sizes, radii, color roles, labels, and whether it is a pushed page, a sheet or a dialog.
- **Every swap of a page, tab, kind or month moves** as a row of `DESIGN.md`'s motion table says. A swap no row covers goes in the PR body for the user to decide.

## Guard hook (`cmd/cloudflare-guard/`)
- **Follow ADR-0019's accident-prevention boundary**: judge changes against accidental mutations and false positives on unrelated commands carrying repo paths, not adversarial shell obfuscation.

## Docs and issues
- **`#N` is a TanStack Source issue or PR number**, never the leading order number in an issue title. Check with `src pr view N` (falling back to `src issue view N`) when not already provided in the review brief and network is available.
- **When a rule would be written as a doc**: prefer a lint check, type or test first. Record hard-to-reverse, non-obvious trade-offs as an ADR (`domain-modeling`); otherwise put behaviour in test names or the PR body.
