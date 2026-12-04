# Coding standards

Read this when reviewing. It holds only judgment calls that CI, lint and tests cannot catch. Terms follow `GLOSSARY.md`.

## Go rules package (`rules/`)
- **Identifiers use current `GLOSSARY.md` terms**: 主類別 `Category`, 子類別 `Subcategory`, 店家 `Merchant`, 開帳日 `OpeningDate`, 分錄 `Posting`, 付款帳戶 `PaymentAccount`.
- **Postings sum to zero**: round once and negate; never round both sides independently.

## Worker (`api/`)
- **No business rules**: the Worker does only Access verification, ledger version checks, format validation and SQL reads/writes (ADR-0008, ADR-0010). A check that needs `GLOSSARY.md` to explain it belongs in `rules/`.
- **One commit is one `db.batch()`**: ledger version guard first, version bump last. Never read before the batch and write based on it (except reading pre-write dates in the same read as the ledger version, ADR-0010).
- **Breaking API format changes**: raise `syncer.APIVersion` and support both formats in the apps, publish and wait for device updates, then raise `MIN_API_VERSION` and deploy the Worker.

## APP screen state (`screen/`)
- **One type with an explicit state for outgoing data**: data transitioning through sending/failed/sent is one type separate from the form; the form edits a copy.

## Docs and issues
- **`#N` is a GitHub issue or PR number**, never the leading order number in an issue title. Check with `gh issue view N` before citing.
- **When a rule would be written as a comment or doc**: prefer a lint check, type or test first. Record hard-to-reverse, non-obvious trade-offs as an ADR (`domain-modeling`); otherwise put behaviour in test names or the PR body.
