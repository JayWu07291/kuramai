---
name: verify-sync-protocol
description: Formally model-check Kuramai's multi-device R2 immutable snapshot sync protocol (sync/coordinator.go, ledger/snapshot_io.go, ledger/write.go) with TLA+ via the /statechart skill. Use whenever changing Pull, Push, ResolveDivergence, RotateKey, VerifyAndSwap, SnapshotBytes, sync_state.json persistence (loadState/saveState/unsaved), or local Commit atomicity.
---

# Verify Kuramai R2 Sync Protocol (Formal Verification)

This skill checks every interleaving of two devices (`phone` and `pc`), concurrent local commits, `sync_state.json` write failures, and process crashes against the promises made by Kuramai's R2 immutable snapshot sync protocol (ADR-0003).

## Properties checked (plain words)

1. **`NoSilentLocalCommitLoss`**
   - **Promise:** A locally committed transaction that has neither been uploaded to R2 nor explicitly discarded by the user (`ResolveUseRemote`) never disappears from that device's local ledger.
   - **Harm if broken:** The user's personal bookkeeping transactions silently vanish without an error or divergence prompt.
2. **`NoEmptySnapshot`**
   - **Promise:** `Push` never uploads an untouched initial ledger (`ledger_version == 0`) to R2.
   - **Harm if broken:** An empty device overwrites the initial sequence slot (`snapshots/000001.enc`) or creates bogus snapshots before the user writes any data.
3. **`SyncedCursorAccurate`**
   - **Promise:** Whenever a device is idle with a clean saved `sync_state.json` (`status == "none"`, no in-memory `unsaved` state, `synced_seq > 0`), R2 contains `synced_seq`, and if `localVer == syncedLedgerVersion` (zero pending changes), the local ledger matches R2's snapshot at `synced_seq`.
   - **Harm if broken:** The device reports zero pending changes at an old sequence while its SQLite file actually holds a different snapshot, causing false divergence on the next commit.
4. **`NoDeadlock`**
   - **Promise:** Within the modeled bound, the protocol never reaches a stuck state from which no valid step can proceed.

## Coverage record and sync commit

- **Last confirmed sync commit:** `8698997fd05fb6050b40770434f7980296c6f13f`
- **Covered files, functions, and model actions:**

| Repo file & function | Atomic step / boundary in code | Model action in `model/SyncProtocol.tla` |
| --- | --- | --- |
| `ledger/write.go` — `Store.Commit` | Single SQLite write under `Store.mu` bumping `ledger_version` | `LocalCommit(d)` |
| `sync/coordinator.go` — `loadState`, `beginState`, `unsavedState.follows` | Flushes compatible in-memory `c.unsaved` before an operation | `EffectiveState(d)` inside start actions |
| `sync/coordinator.go` — `Coordinator.pull` (list + `LedgerVersion` check + `GetObject`) | Network fetch outside `Store.mu`; records `StatusDiverged` if `local != st.SyncedLedgerVersion` | `PullStart(d)` |
| `sync/coordinator.go` — `Coordinator.adopt` + `ledger/snapshot_io.go` — `Store.VerifyAndSwap` | Atomic swap under `Store.mu` checking `expectedVersion == &st.SyncedLedgerVersion`; `ErrVersionConflict` records `StatusDiverged` | `PullSwap(d)` |
| `sync/coordinator.go` — `Coordinator.markSynced`, `saveState` | Separate disk write to `<env>.sync_state.json`; failure keeps `c.unsaved` in memory | `PullMarkSynced(d)`, `PullMarkFail(d)`, `PushMarkSynced(d)`, `PushMarkFail(d)` |
| `sync/coordinator.go` — `Coordinator.PushWithOptions` + `ledger/snapshot_io.go` — `Store.SnapshotBytes` | Checks `blocked(st)` and `local != st.SyncedLedgerVersion`; captures `(raw, version)` atomically under `Store.mu` | `PushSnap(d)` |
| `sync/coordinator.go` — `Coordinator.upload` (`PutObjectIfNoneMatch`) | Atomic CAS on `snapshots/<seq>.enc`; `412` records `StatusDiverged` | `PushPut(d)` |
| `sync/coordinator.go` — `Coordinator.ResolveDivergence(ResolveUseRemote)` | User explicitly replaces local DB with R2 head (`expectedVersion = nil`) | `ResolveUseRemote(d)` |
| `sync/coordinator.go` — `Coordinator.ResolveDivergence(ResolveForcePushLocal)` | Captures local DB and uploads to `head + 1` via `PutObjectIfNoneMatch` | `ResolveForcePushSnap(d)` -> `PushPut(d)` |
| `sync/coordinator.go` — `Coordinator.RotateKey` (`loadRotationSource` `src.adopt = true` + `uploadWithNewKey` + `commitRotation`) | Checks `local == st.SyncedLedgerVersion`, uploads `remote` at `head + 1`, then calls `adopt(..., &expected)`; `ErrVersionConflict` preserves local DB and records `StatusDiverged`, swap success proceeds to `markSynced` | `RotateAdoptUpload(d)`, `RotateAdoptCommit(d)` -> `PullMarkSynced(d)` / `PullMarkFail(d)` |
| Process termination / iOS background kill | Drops in-memory `pc`, `op`, `c.unsaved`, `c.base`; preserves SQLite DB, `sync_state.json`, and R2 | `Crash(d)` |

### Check whether your change touches covered code

Run:

```bash
git diff 8698997fd05fb6050b40770434f7980296c6f13f -- sync/coordinator.go ledger/snapshot_io.go ledger/write.go
```

If the diff touches any function in the table above (or adds a new caller/path that swaps the SQLite DB, writes `sync_state.json`, or uploads snapshots), you must re-verify the model before merging.

## Run and read results with `/statechart`

Always run and read the TLA+ model using the pstack **`/statechart`** skill against these files:

- Spec: `.agents/skills/verify-sync-protocol/model/SyncProtocol.tla`
- Config: `.agents/skills/verify-sync-protocol/model/SyncProtocol.cfg`
- View: `.agents/skills/verify-sync-protocol/model/SyncProtocol.view.mjs`

Direct `/statechart` output to a fresh scratch directory outside the repo (for example `/tmp/kuramai-sync-formal-<run-id>`) so generated charts and reports never enter the Git checkout. Read every invariant verdict, shortest counterexample path, and state chart through `/statechart` (`report.md` and `chart.mmd`).

## Known baseline findings at sync commit `8698997`

At `8698997fd05fb6050b40770434f7980296c6f13f`, `NoSilentLocalCommitLoss`, `NoEmptySnapshot`, and `NoDeadlock` all hold across all 11,543 distinct states (including the `RotateKey` adopt path, where `commitRotation` checks `expectedVersion == &st.SyncedLedgerVersion` and records `StatusDiverged` on `ErrVersionConflict`).

One accepted architectural tradeoff remains (do not weaken the invariant to hide it):

1. **`SyncedCursorAccurate` breaks (11 steps) in `Coordinator.adopt` (`sync/coordinator.go`), accepted tradeoff (ADR-0003):**
   `VerifyAndSwap` writes `<env>.db` and `markSynced` writes `<env>.sync_state.json` in two separate non-atomic disk operations. If a device pulls a `ResolveForcePushLocal` snapshot whose `ledger_version` equals its previous `SyncedLedgerVersion` (e.g., both `seq=1` and `seq=2` have `ver=1`) and crashes after `VerifyAndSwap` before `markSynced` persists, the restarted device has `sync_state.json` claiming clean sync at `seq=1` with `0` pending changes while `<env>.db` holds `seq=2`'s transactions. Per `docs/adr/0003-single-writer-r2-immutable-snapshots-bucket-lock.md`, keeping `.db` and `sync_state.json` separate is intentional: no local data is lost, the next `Pull` (including iPhone cold start) heals the cursor automatically, and an offline commit before `Pull` at worst triggers one recoverable false-divergence prompt.

## Telling a real bug from a modeling error

When `/statechart` reports a new violation (or a shorter path for an existing one):

1. Read the shortest counterexample in `report.md` and map each step to its Go function in the coverage table above.
2. Replay the exact sequence of actions as a Go test in `sync/` or `ledger/` (using hooks like `afterPut` in `sync/state_unknown_test.go` or `VerifyAndSwap` hooks to trigger the exact interleaving).
3. **If the Go replay reproduces the bad state:** it is a real bug. Report it with the shortest trace in Kuramai's domain terms; do not weaken the invariant.
4. **If the real Go code prevents a transition that the model allowed:** the model is stale or too loose. Tighten the model step to match the real Go guard, document the line reference, and rerun `/statechart`.

## Updating the verification after an intended code change

1. Inspect `git diff` on the covered files and update `.agents/skills/verify-sync-protocol/model/SyncProtocol.tla` (and `SyncProtocol.view.mjs` if new states/actions were added) so every indivisible model step still matches one indivisible step in Go.
2. Run the model via `/statechart` into a fresh `/tmp` directory.
3. Prove any new or modified guard is actually checked: temporarily break that guard in a scratch copy of the `.tla` file, confirm `/statechart` catches the invariant failure, then discard the scratch copy.
4. Only after confirming the model accurately describes the new code and passes (or fails solely on documented open findings), update the **Coverage record**, **Known baseline findings**, and **Last confirmed sync commit** in this file to the new commit SHA.

## Scope, bounds, and exclusions

- **Bounds:** `Devices = {"phone", "pc"}`, `MaxCommits = 2`, `MaxSeq = 3` (11,543 distinct states explored in ~1 second).
- **Verified inside bounds:** multi-device `Pull`, `Push`, `ResolveUseRemote`, `ResolveForcePushLocal`, `RotateKey` adopt path, concurrent `LocalCommit`, `saveState` failure with `c.unsaved` recovery (`Follows`), and mid-operation `Crash`.
- **Not covered by this model:**
  - `StatusAuthFailed403` and `Pair` re-authentication flows.
  - `CleanupIfDue` / 30-snapshot + 31-day Bucket Lock retention pruning.
  - `RestoreSnapshot` (old recovery key decryption and head+1 re-upload) and `RotateKey` non-adopt (`head <= syncedSeq`) branch.
  - `app/ios/backend.go` `uploadGuard` and dual-worker (`dbWorker`/`netWorker`) scheduling wrapper around `Coordinator`.
  - `cmd/kuramai/` CLI wrapper layer around `Coordinator` and `ledger.Store` (`openEnv` / `dropOrphanedSyncState` / `dropSyncStateOfEmptyLedger`, `write_sync.go` `ensureSyncStateMatchesLedger` and `runWrite` Pull→Commit→Push orchestration, `runSync` catch-up loop, `pair remove` / `Unpair`, and `reconcile commit --sync`).
  - Cryptographic primitives (`SealSnapshot`/`OpenSnapshot`), SQLite file corruption, or runs with >2 devices, >2 commits, or >3 snapshots.
