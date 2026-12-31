---------------------------- MODULE SyncProtocol ----------------------------
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS Devices, MaxCommits, MaxSeq

VARIABLES
    r2,
    nextTx,
    localTxs,
    localVer,
    diskState,
    unsaved,
    baseState,
    pc,
    op,
    mustPreserve

vars == <<r2, nextTx, localTxs, localVer, diskState, unsaved, baseState, pc, op, mustPreserve>>

NoneState == [seq |-> 0, ver |-> 0, status |-> "none"]
EmptyOp == [targetSeq |-> 0, expectedVer |-> 0, snapTxs |-> {}, snapVer |-> 0]
NoUnsaved == [present |-> FALSE, state |-> NoneState, base |-> NoneState]

OlderCursor(a, b) == a.seq < b.seq /\ a.ver <= b.ver

Follows(u, disk) ==
    /\ disk.status = u.base.status
    /\ \/ (disk.seq = u.base.seq /\ disk.ver = u.base.ver)
       \/ OlderCursor(disk, u.state)

EffectiveState(d) ==
    IF unsaved[d].present /\ Follows(unsaved[d], diskState[d])
    THEN unsaved[d].state
    ELSE diskState[d]

Init ==
    /\ r2 = <<>>
    /\ nextTx = 1
    /\ localTxs = [d \in Devices |-> {}]
    /\ localVer = [d \in Devices |-> 0]
    /\ diskState = [d \in Devices |-> NoneState]
    /\ unsaved = [d \in Devices |-> NoUnsaved]
    /\ baseState = [d \in Devices |-> NoneState]
    /\ pc = [d \in Devices |-> "idle"]
    /\ op = [d \in Devices |-> EmptyOp]
    /\ mustPreserve = [d \in Devices |-> {}]

(* ledger/write.go: Store.Commit *)
LocalCommit(d) ==
    /\ nextTx <= MaxCommits
    /\ localTxs' = [localTxs EXCEPT ![d] = @ \cup {nextTx}]
    /\ localVer' = [localVer EXCEPT ![d] = @ + 1]
    /\ mustPreserve' = [mustPreserve EXCEPT ![d] = @ \cup {nextTx}]
    /\ nextTx' = nextTx + 1
    /\ UNCHANGED <<r2, diskState, unsaved, baseState, pc, op>>

(* sync/coordinator.go: Coordinator.loadState + Coordinator.beginState + Coordinator.pull *)
PullStart(d) ==
    /\ pc[d] = "idle"
    /\ LET st == EffectiveState(d)
           head == Len(r2)
       IN
       /\ st.status = "none"
       /\ head > st.seq
       /\ IF localVer[d] # st.ver
          THEN
              /\ diskState' = [diskState EXCEPT ![d] = [st EXCEPT !.status = "diverged"]]
              /\ unsaved' = [unsaved EXCEPT ![d] = NoUnsaved]
              /\ baseState' = [baseState EXCEPT ![d] = [st EXCEPT !.status = "diverged"]]
              /\ UNCHANGED <<r2, nextTx, localTxs, localVer, pc, op, mustPreserve>>
          ELSE
              /\ diskState' = [diskState EXCEPT ![d] = st]
              /\ unsaved' = [unsaved EXCEPT ![d] = NoUnsaved]
              /\ baseState' = [baseState EXCEPT ![d] = st]
              /\ pc' = [pc EXCEPT ![d] = "pull_fetched"]
              /\ op' = [op EXCEPT ![d] = [
                    targetSeq |-> head,
                    expectedVer |-> st.ver,
                    snapTxs |-> r2[head].txs,
                    snapVer |-> r2[head].ver
                 ]]
              /\ UNCHANGED <<r2, nextTx, localTxs, localVer, mustPreserve>>

(* sync/coordinator.go: Coordinator.adopt + ledger/snapshot_io.go: Store.VerifyAndSwap *)
PullSwap(d) ==
    /\ pc[d] = "pull_fetched"
    /\ IF localVer[d] # op[d].expectedVer
       THEN
           /\ diskState' = [diskState EXCEPT ![d] = [baseState[d] EXCEPT !.status = "diverged"]]
           /\ unsaved' = [unsaved EXCEPT ![d] = NoUnsaved]
           /\ baseState' = [baseState EXCEPT ![d] = [baseState[d] EXCEPT !.status = "diverged"]]
           /\ pc' = [pc EXCEPT ![d] = "idle"]
           /\ op' = [op EXCEPT ![d] = EmptyOp]
           /\ UNCHANGED <<r2, nextTx, localTxs, localVer, mustPreserve>>
       ELSE
           /\ localTxs' = [localTxs EXCEPT ![d] = op[d].snapTxs]
           /\ localVer' = [localVer EXCEPT ![d] = op[d].snapVer]
           /\ pc' = [pc EXCEPT ![d] = "pull_mark"]
           /\ UNCHANGED <<r2, nextTx, diskState, unsaved, baseState, op, mustPreserve>>

(* sync/coordinator.go: Coordinator.markSynced -> saveState succeeds *)
PullMarkSynced(d) ==
    /\ pc[d] = "pull_mark"
    /\ LET nextSt == [seq |-> op[d].targetSeq, ver |-> op[d].snapVer, status |-> "none"]
       IN
       /\ diskState' = [diskState EXCEPT ![d] = nextSt]
       /\ unsaved' = [unsaved EXCEPT ![d] = NoUnsaved]
       /\ baseState' = [baseState EXCEPT ![d] = nextSt]
       /\ pc' = [pc EXCEPT ![d] = "idle"]
       /\ op' = [op EXCEPT ![d] = EmptyOp]
       /\ UNCHANGED <<r2, nextTx, localTxs, localVer, mustPreserve>>

(* sync/coordinator.go: Coordinator.markSynced -> saveState fails, stored in c.unsaved *)
PullMarkFail(d) ==
    /\ pc[d] = "pull_mark"
    /\ LET nextSt == [seq |-> op[d].targetSeq, ver |-> op[d].snapVer, status |-> "none"]
       IN
       /\ unsaved' = [unsaved EXCEPT ![d] = [present |-> TRUE, state |-> nextSt, base |-> baseState[d]]]
       /\ pc' = [pc EXCEPT ![d] = "idle"]
       /\ op' = [op EXCEPT ![d] = EmptyOp]
       /\ UNCHANGED <<r2, nextTx, localTxs, localVer, diskState, baseState, mustPreserve>>

(* sync/coordinator.go: Coordinator.PushWithOptions + ledger/snapshot_io.go: Store.SnapshotBytes *)
PushSnap(d) ==
    /\ pc[d] = "idle"
    /\ LET st == EffectiveState(d)
       IN
       /\ st.status = "none"
       /\ localVer[d] # st.ver
       /\ st.seq + 1 <= MaxSeq
       /\ diskState' = [diskState EXCEPT ![d] = st]
       /\ unsaved' = [unsaved EXCEPT ![d] = NoUnsaved]
       /\ baseState' = [baseState EXCEPT ![d] = st]
       /\ pc' = [pc EXCEPT ![d] = "push_ready"]
       /\ op' = [op EXCEPT ![d] = [
             targetSeq |-> st.seq + 1,
             expectedVer |-> 0,
             snapTxs |-> localTxs[d],
             snapVer |-> localVer[d]
          ]]
       /\ UNCHANGED <<r2, nextTx, localTxs, localVer, mustPreserve>>

(* sync/coordinator.go: Coordinator.upload -> PutObjectIfNoneMatch *)
PushPut(d) ==
    /\ pc[d] = "push_ready"
    /\ IF op[d].targetSeq <= Len(r2)
       THEN
           /\ diskState' = [diskState EXCEPT ![d] = [baseState[d] EXCEPT !.status = "diverged"]]
           /\ unsaved' = [unsaved EXCEPT ![d] = NoUnsaved]
           /\ baseState' = [baseState EXCEPT ![d] = [baseState[d] EXCEPT !.status = "diverged"]]
           /\ pc' = [pc EXCEPT ![d] = "idle"]
           /\ op' = [op EXCEPT ![d] = EmptyOp]
           /\ UNCHANGED <<r2, nextTx, localTxs, localVer, mustPreserve>>
       ELSE
           /\ op[d].targetSeq = Len(r2) + 1
           /\ r2' = Append(r2, [txs |-> op[d].snapTxs, ver |-> op[d].snapVer])
           /\ mustPreserve' = [x \in Devices |-> mustPreserve[x] \ op[d].snapTxs]
           /\ pc' = [pc EXCEPT ![d] = "push_mark"]
           /\ UNCHANGED <<nextTx, localTxs, localVer, diskState, unsaved, baseState, op>>

(* sync/coordinator.go: Coordinator.markSynced after PushPut *)
PushMarkSynced(d) ==
    /\ pc[d] = "push_mark"
    /\ LET nextSt == [seq |-> op[d].targetSeq, ver |-> op[d].snapVer, status |-> "none"]
       IN
       /\ diskState' = [diskState EXCEPT ![d] = nextSt]
       /\ unsaved' = [unsaved EXCEPT ![d] = NoUnsaved]
       /\ baseState' = [baseState EXCEPT ![d] = nextSt]
       /\ pc' = [pc EXCEPT ![d] = "idle"]
       /\ op' = [op EXCEPT ![d] = EmptyOp]
       /\ UNCHANGED <<r2, nextTx, localTxs, localVer, mustPreserve>>

PushMarkFail(d) ==
    /\ pc[d] = "push_mark"
    /\ LET nextSt == [seq |-> op[d].targetSeq, ver |-> op[d].snapVer, status |-> "none"]
       IN
       /\ unsaved' = [unsaved EXCEPT ![d] = [present |-> TRUE, state |-> nextSt, base |-> baseState[d]]]
       /\ pc' = [pc EXCEPT ![d] = "idle"]
       /\ op' = [op EXCEPT ![d] = EmptyOp]
       /\ UNCHANGED <<r2, nextTx, localTxs, localVer, diskState, baseState, mustPreserve>>

(* sync/coordinator.go: Coordinator.ResolveDivergence(ResolveUseRemote) *)
ResolveUseRemote(d) ==
    /\ pc[d] = "idle"
    /\ LET st == EffectiveState(d)
           head == Len(r2)
       IN
       /\ st.status = "diverged"
       /\ head > 0
       /\ localTxs' = [localTxs EXCEPT ![d] = r2[head].txs]
       /\ localVer' = [localVer EXCEPT ![d] = r2[head].ver]
       /\ mustPreserve' = [mustPreserve EXCEPT ![d] = {}]
       /\ diskState' = [diskState EXCEPT ![d] = [seq |-> head, ver |-> r2[head].ver, status |-> "none"]]
       /\ unsaved' = [unsaved EXCEPT ![d] = NoUnsaved]
       /\ baseState' = [baseState EXCEPT ![d] = [seq |-> head, ver |-> r2[head].ver, status |-> "none"]]
       /\ UNCHANGED <<r2, nextTx, pc, op>>

(* sync/coordinator.go: Coordinator.ResolveDivergence(ResolveForcePushLocal) *)
ResolveForcePushSnap(d) ==
    /\ pc[d] = "idle"
    /\ LET st == EffectiveState(d)
           head == Len(r2)
       IN
       /\ st.status = "diverged"
       /\ head + 1 <= MaxSeq
       /\ diskState' = [diskState EXCEPT ![d] = st]
       /\ unsaved' = [unsaved EXCEPT ![d] = NoUnsaved]
       /\ baseState' = [baseState EXCEPT ![d] = st]
       /\ pc' = [pc EXCEPT ![d] = "push_ready"]
       /\ op' = [op EXCEPT ![d] = [
             targetSeq |-> head + 1,
             expectedVer |-> 0,
             snapTxs |-> localTxs[d],
             snapVer |-> localVer[d]
          ]]
       /\ UNCHANGED <<r2, nextTx, localTxs, localVer, mustPreserve>>

(* sync/coordinator.go: Coordinator.RotateKey -> loadRotationSource (src.adopt = true) + uploadWithNewKey *)
RotateAdoptUpload(d) ==
    /\ pc[d] = "idle"
    /\ LET st == EffectiveState(d)
           head == Len(r2)
       IN
       /\ st.status = "none"
       /\ head > st.seq
       /\ head + 1 <= MaxSeq
       /\ localVer[d] = st.ver
       /\ diskState' = [diskState EXCEPT ![d] = st]
       /\ unsaved' = [unsaved EXCEPT ![d] = NoUnsaved]
       /\ baseState' = [baseState EXCEPT ![d] = st]
       /\ r2' = Append(r2, r2[head])
       /\ pc' = [pc EXCEPT ![d] = "rotate_adopt_commit"]
       /\ op' = [op EXCEPT ![d] = [
             targetSeq |-> head + 1,
             expectedVer |-> st.ver,
             snapTxs |-> r2[head].txs,
             snapVer |-> r2[head].ver
          ]]
       /\ UNCHANGED <<nextTx, localTxs, localVer, mustPreserve>>

RotateAdoptCommit(d) ==
    /\ pc[d] = "rotate_adopt_commit"
    /\ IF localVer[d] # op[d].expectedVer
       THEN
           /\ diskState' = [diskState EXCEPT ![d] = [baseState[d] EXCEPT !.status = "diverged"]]
           /\ unsaved' = [unsaved EXCEPT ![d] = NoUnsaved]
           /\ baseState' = [baseState EXCEPT ![d] = [baseState[d] EXCEPT !.status = "diverged"]]
           /\ pc' = [pc EXCEPT ![d] = "idle"]
           /\ op' = [op EXCEPT ![d] = EmptyOp]
           /\ UNCHANGED <<r2, nextTx, localTxs, localVer, mustPreserve>>
       ELSE
           /\ localTxs' = [localTxs EXCEPT ![d] = op[d].snapTxs]
           /\ localVer' = [localVer EXCEPT ![d] = op[d].snapVer]
           /\ pc' = [pc EXCEPT ![d] = "pull_mark"]
           /\ UNCHANGED <<r2, nextTx, diskState, unsaved, baseState, op, mustPreserve>>

(* Process crash or app kill: drops in-memory pc, op, unsaved, baseState *)
Crash(d) ==
    /\ (pc[d] # "idle" \/ unsaved[d].present)
    /\ pc' = [pc EXCEPT ![d] = "idle"]
    /\ op' = [op EXCEPT ![d] = EmptyOp]
    /\ unsaved' = [unsaved EXCEPT ![d] = NoUnsaved]
    /\ baseState' = [baseState EXCEPT ![d] = NoneState]
    /\ UNCHANGED <<r2, nextTx, localTxs, localVer, diskState, mustPreserve>>

StutterAtBound ==
    /\ nextTx > MaxCommits
    /\ \A d \in Devices : pc[d] = "idle"
    /\ UNCHANGED vars

Next ==
    \/ \E d \in Devices : LocalCommit(d)
    \/ \E d \in Devices : PullStart(d)
    \/ \E d \in Devices : PullSwap(d)
    \/ \E d \in Devices : PullMarkSynced(d)
    \/ \E d \in Devices : PullMarkFail(d)
    \/ \E d \in Devices : PushSnap(d)
    \/ \E d \in Devices : PushPut(d)
    \/ \E d \in Devices : PushMarkSynced(d)
    \/ \E d \in Devices : PushMarkFail(d)
    \/ \E d \in Devices : ResolveUseRemote(d)
    \/ \E d \in Devices : ResolveForcePushSnap(d)
    \/ \E d \in Devices : RotateAdoptUpload(d)
    \/ \E d \in Devices : RotateAdoptCommit(d)
    \/ \E d \in Devices : Crash(d)
    \/ StutterAtBound

Spec == Init /\ [][Next]_vars

(* INVARIANT 1: No committed unpushed local transaction is ever silently lost *)
NoSilentLocalCommitLoss ==
    \A d \in Devices : mustPreserve[d] \subseteq localTxs[d]

(* INVARIANT 2: No empty initial ledger is ever uploaded *)
NoEmptySnapshot ==
    \A i \in 1..Len(r2) : r2[i].ver > 0

(* INVARIANT 3: Clean synced cursor matches R2 snapshot when no local writes pending *)
SyncedCursorAccurate ==
    \A d \in Devices :
        (pc[d] = "idle" /\ diskState[d].status = "none" /\ ~unsaved[d].present /\ diskState[d].seq > 0)
        => /\ diskState[d].seq <= Len(r2)
           /\ (localVer[d] = diskState[d].ver => localTxs[d] = r2[diskState[d].seq].txs)

=============================================================================
