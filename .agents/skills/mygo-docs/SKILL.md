---
name: mygo-docs
description: Look up pinned MyGo documentation and Go API signatures progressively via cmd/mygodocs instead of grepping or reading module cache docs directly. Use whenever verifying MyGo widget options, dialogs, inputs, style attributes, animations, migration changes, or exact Go signatures, including as a lookup companion during mygo-skills UI work.
---

# MyGo local documentation lookup

Complements `mygo-skills`: `mygo-skills` (`go tool mygo skills get maintenance`) holds signal, lifetime, threading, styling, and upgrade practices; this skill governs progressive lookup against the version pinned in `go.mod` through `go run ./cmd/mygodocs`. All content comes live from the pinned module cache (default English `docs/`; pass `--lang zh` only when Chinese docs are explicitly requested; pass `--version <ver>` only when comparing another version).

## Lookup workflow

1. **Locate candidate pages with `outline`.** Filter first instead of dumping the full tree:
   ```sh
   go run ./cmd/mygodocs outline --prefix ui/ --filter <keyword>
   go run ./cmd/mygodocs outline --filter <keyword> --depth 3
   ```
   Done when the target file path and section slug are identified.

2. **Read only the target section with `read`.** Request one section at a time so output stays within the default 8,000-character fence-safe budget:
   ```sh
   go run ./cmd/mygodocs read --file <path> --section <slug-or-heading>
   ```
   If the output reports `[TRUNCATED]`, narrow to one of its listed child subsections with `--section` before paging with `--offset`.

3. **Follow outbound links within a 2-hop, cycle-free bound.** When a section points to a related page:
   - Map reachable pages and cycle boundaries with `go run ./cmd/mygodocs follow --file <path> --section <slug> --max-hops 2`, or
   - Pass already-read files on each step: `go run ./cmd/mygodocs read --file <next> --section <frag> --visited <a.md,b.md> --hop 1 --max-hops 2`.
   Stop as soon as a link hits a previously visited page (cycle) or reaches hop 2.

4. **Confirm exact Go signatures with `doc`.** Before writing or changing code, verify exported types, parameters, and methods directly from the pinned module:
   ```sh
   go run ./cmd/mygodocs doc ui.<Symbol>
   go run ./cmd/mygodocs doc style.<Attr>
   go run ./cmd/mygodocs doc mygo.<Symbol>
   ```

5. **Converge early.** Stop querying as soon as the needed Go signatures and behavioral rules are confirmed (typically 2–6 `mygodocs` calls total). For UI changes, prefer existing patterns in `app/ios/` and verify remaining details with `go build` / `go test` instead of exhaustively inspecting adjacent widgets. Summarize only the confirmed API signatures, behavioral constraints, and exact source citations (`mygo@<version> docs/<path>:<start>-<end>`).
