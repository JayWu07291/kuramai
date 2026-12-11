# Coding standards

Read this when reviewing. It holds only judgment calls that CI, lint and tests cannot catch. Terms follow `GLOSSARY.md`.

## Go rules package (`rules/`)
- **Identifiers use current `GLOSSARY.md` terms**: 主類別 `Category`, 子類別 `Subcategory`, 店家 `Merchant`, 開帳日 `OpeningDate`, 付款帳戶 `PaymentAccount`.

## iPhone UI (`app/ios/`)
- **Every view matches the prototype** in `E:/kuramai-iPhone`, read in its README's order (`DECISIONS.md` > `DESIGN.md` > `index.html`): layout, sizes, radii, color roles, labels, and whether it is a pushed page, a sheet or a dialog.
- **Every swap of a page, tab, kind or month moves** as a row of `DESIGN.md`'s motion table or `DECISIONS.md`'s 動畫 says. A swap no row covers goes in the PR body for the user to decide.

## Docs and issues
- **`#N` is a GitHub issue or PR number**, never the leading order number in an issue title. Check with `gh issue view N` before citing.
- **When a rule would be written as a comment or doc**: prefer a lint check, type or test first. Record hard-to-reverse, non-obvious trade-offs as an ADR (`domain-modeling`); otherwise put behaviour in test names or the PR body.
