export const title = "Kuramai R2 Snapshot Sync Protocol";

const seqLen = (s) => (s && typeof s === "object" ? Object.keys(s).length : 0);

const devLabel = (pc, st, unsaved, localVer) => {
  if (pc === "pull_fetched") return "Pulling remote";
  if (pc === "pull_mark") return "Swapped DB, saving state";
  if (pc === "push_ready") return "Snapshot ready to upload";
  if (pc === "push_mark") return "Uploaded, saving state";
  if (pc === "rotate_adopt_commit") return "Rotated key, adopting remote";
  if (st.status === "diverged") return "Diverged";
  if (unsaved.present) return "State unsaved";
  if (localVer !== st.ver) return "Local changes pending";
  if (st.seq === 0) return "Fresh";
  return "Synced";
};

export const state = (v) => ({
  Phone: devLabel(v.pc.phone, v.diskState.phone, v.unsaved.phone, v.localVer.phone),
  PC: devLabel(v.pc.pc, v.diskState.pc, v.unsaved.pc, v.localVer.pc),
});

export const step = (action, from, to) => {
  const newDiverged =
    (from.diskState.phone.status !== "diverged" && to.diskState.phone.status === "diverged") ||
    (from.diskState.pc.status !== "diverged" && to.diskState.pc.status === "diverged");

  switch (action) {
    case "LocalCommit":
      return "device commits local transaction";
    case "PullStart":
      return newDiverged
        ? "pull detects divergence"
        : "pull fetches newer R2 snapshot";
    case "PullSwap":
      return newDiverged
        ? "VerifyAndSwap aborts on version conflict"
        : "VerifyAndSwap replaces local DB";
    case "PullMarkSynced":
    case "PushMarkSynced":
      return "sync_state.json saved";
    case "PullMarkFail":
    case "PushMarkFail":
      return "sync_state.json write fails";
    case "PushSnap":
      return "SnapshotBytes captures local DB";
    case "PushPut":
      return seqLen(to.r2) > seqLen(from.r2)
        ? "PutObjectIfNoneMatch uploads snapshot"
        : "PutObjectIfNoneMatch gets 412 conflict";
    case "ResolveUseRemote":
      return "user resolves with remote snapshot";
    case "ResolveForcePushSnap":
      return "user resolves by force-pushing local";
    case "RotateAdoptUpload":
      return "RotateKey uploads re-encrypted remote head";
    case "RotateAdoptCommit":
      return newDiverged
        ? "commitRotation aborts on version conflict"
        : "commitRotation replaces local DB";
    case "Crash":
      return "process crashes or restarts";
    case "StutterAtBound":
      return null;
    default:
      return action;
  }
};
