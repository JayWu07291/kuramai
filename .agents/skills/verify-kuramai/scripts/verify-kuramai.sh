#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(dirname "${BASH_SOURCE[0]}")"
EXPECTED_PROTOCOL_VERSION=2
RUN_MARKER=".kuramai-verify-run"

die() {
  printf 'ERROR: %s\n' "$*" >&2
  exit 1
}

require_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "missing required command: $1"
}

matches_ascii() {
  local LC_ALL=C
  [[ "$1" =~ $2 ]]
}

require_protocol_v2() {
  local source="$1" envelope="$2"
  printf '%s' "$envelope" | python3 -E "$SCRIPT_DIR/evidence.py" check-protocol "$EXPECTED_PROTOCOL_VERSION" \
    || die "$source invalid JSON or protocol_version mismatch (want integer $EXPECTED_PROTOCOL_VERSION)"
}

require_isolated_evidence() {
  local run_dir="$1" evidence_dir="$2"
  [[ ! -L "$evidence_dir" ]] || die "evidence directory is a symbolic link: $evidence_dir"
  python3 -E "$SCRIPT_DIR/evidence.py" check-isolated "$run_dir" "$evidence_dir" \
    || die "evidence directory must be outside the run directory so cleanup preserves proof artifacts"
}

require_pinned_evidence() {
  [[ -d "$EVIDENCE_DIR" && ! -L "$EVIDENCE_DIR" ]] \
    || die "evidence directory is missing or a symbolic link: $EVIDENCE_DIR"
  python3 -E "$SCRIPT_DIR/evidence.py" check-evidence-dir "$EVIDENCE_DIR" "$EVIDENCE_DIR_ID" \
    || die "evidence directory is not the one that launch recorded: $EVIDENCE_DIR"
}

HELD_LOCK=""
LAUNCH_RUN_ID=""
LAUNCH_RUN_DIR=""
LAUNCH_TOKEN=""
LAUNCH_NONCE=""
LAUNCH_NEW_EVIDENCE_DIR=""

acquire_run_lock() {
  local lock="/tmp/kuramai-verify-lock-$1" waited=0
  [[ "$HELD_LOCK" != "$lock" ]] || return 0
  until mkdir -m 0700 "$lock" 2>/dev/null; do
    if [[ "$waited" -ge 100 ]]; then
      printf 'ERROR: timed out waiting for the run lock. If no launch or cleanup of this run is active, remove it with rmdir: %s\n' "$lock" >&2
      return 1
    fi
    sleep 0.1
    waited=$((waited + 1))
  done
  HELD_LOCK="$lock"
}

release_run_lock() {
  [[ -n "$HELD_LOCK" ]] || return 0
  rmdir "$HELD_LOCK" || true
  HELD_LOCK=""
}

detach_and_delete_locked_run_dir() {
  local run_dir="$1" removing="$1.removing.$$"
  python3 -E "$SCRIPT_DIR/evidence.py" rename-dir "$run_dir" "$removing" || return 1
  release_run_lock
  rm -rf "$removing" || return 1
}

owns_launch() {
  [[ -f "$LAUNCH_TOKEN" && "$(cat "$LAUNCH_TOKEN" 2>/dev/null)" == "$LAUNCH_NONCE" ]]
}

rollback_launch() {
  if [[ -n "$LAUNCH_NEW_EVIDENCE_DIR" ]]; then
    rmdir "$LAUNCH_NEW_EVIDENCE_DIR" 2>/dev/null || true
  fi
  [[ -n "$LAUNCH_RUN_DIR" ]] || return 0
  if acquire_run_lock "$LAUNCH_RUN_ID" && owns_launch; then
    detach_and_delete_locked_run_dir "$LAUNCH_RUN_DIR" || true
  fi
}

on_exit() {
  rollback_launch
  release_run_lock
}

load_env() {
  local run_dir="$1"
  [[ -n "$run_dir" ]] || die "--run-dir is required"
  [[ -f "$run_dir/env.sh" ]] || die "run environment not found: $run_dir/env.sh"
  source "$run_dir/env.sh"
}

cmd_launch() {
  require_cmd go
  require_cmd git
  require_cmd python3

  local run_id=""
  local do_seed="false"
  local today="2026-11-12"
  local evidence_dir=""
  local explicit_evidence="false"

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --run-id)
        run_id="${2:-}"
        shift 2
        ;;
      --seed)
        do_seed="true"
        shift
        ;;
      --today)
        today="${2:-}"
        shift 2
        ;;
      --evidence-dir)
        evidence_dir="${2:-}"
        explicit_evidence="true"
        shift 2
        ;;
      *)
        die "unknown launch flag: $1"
        ;;
    esac
  done

  if [[ -z "$run_id" ]]; then
    run_id="$(date -u +%Y%m%dT%H%M%SZ)-$$"
  fi
  matches_ascii "$run_id" '^[A-Za-z0-9][A-Za-z0-9_.-]*$' || die "--run-id must match [A-Za-z0-9][A-Za-z0-9_.-]*: $run_id"
  [[ "$run_id" != *..* ]] || die "--run-id must not contain ..: $run_id"
  case "$(printf '%s' "$run_id" | tr '[:upper:]' '[:lower:]')" in
    evidence-*|lock-*|*.removing.*)
      die "--run-id must not start with evidence- or lock-, or contain .removing. (reserved for this script): $run_id"
      ;;
  esac
  if [[ "$explicit_evidence" == "true" ]]; then
    [[ -n "$evidence_dir" ]] || die "--evidence-dir must not be empty"
  else
    evidence_dir="/tmp/kuramai-verify-evidence-${run_id}"
  fi

  local repo_root
  repo_root="$(git rev-parse --show-toplevel)"
  local run_dir="/tmp/kuramai-verify-${run_id}"

  require_isolated_evidence "$run_dir" "$evidence_dir"
  [[ "$explicit_evidence" == "true" || ! -e "$evidence_dir" ]] \
    || die "evidence directory already exists, use a new --run-id or pass --evidence-dir to reuse it: $evidence_dir"
  [[ ! -e "$evidence_dir" || -d "$evidence_dir" ]] || die "--evidence-dir is not a directory: $evidence_dir"

  acquire_run_lock "$run_id" || die "cannot lock the run ID: $run_id"
  mkdir -m 0700 "$run_dir" || die "cannot create the run directory, use a new --run-id or clean it up first: $run_dir"
  LAUNCH_NONCE="$$.$RANDOM$RANDOM$RANDOM"
  LAUNCH_TOKEN="$run_dir/.kuramai-verify-launch.$LAUNCH_NONCE"
  LAUNCH_RUN_ID="$run_id"
  LAUNCH_RUN_DIR="$run_dir"
  printf '%s\n' "$LAUNCH_NONCE" > "$LAUNCH_TOKEN"
  release_run_lock

  if [[ "$explicit_evidence" == "false" ]]; then
    mkdir -m 0700 "$evidence_dir" || die "cannot create the evidence directory: $evidence_dir"
    LAUNCH_NEW_EVIDENCE_DIR="$evidence_dir"
  fi
  local prepared evidence_dir_id
  prepared="$(python3 -E "$SCRIPT_DIR/evidence.py" prepare-evidence "$run_dir" "$evidence_dir")" \
    || die "cannot prepare the evidence directory: $evidence_dir"
  evidence_dir_id="${prepared%%$'\n'*}"
  evidence_dir="${prepared#*$'\n'}"
  if command -v cygpath >/dev/null 2>&1; then
    evidence_dir="$(cygpath -u "$evidence_dir")"
  fi
  mkdir -p "$run_dir/bin" "$run_dir/appdata/kuramai"

  local git_sha
  git_sha="$(git -C "$repo_root" rev-parse --short HEAD 2>/dev/null || printf 'nogit')"
  local expected_version="verify-${git_sha}"
  local goos
  goos="$(go env GOOS)"
  local bin_path="$run_dir/bin/kuramai"
  local build_mode="overlay-plain-creds"

  if [[ "$goos" == "windows" ]]; then
    bin_path="${bin_path}.exe"
    build_mode="native-dpapi"
    (
      cd "$repo_root"
      go build -ldflags "-X main.version=${expected_version}" -o "$bin_path" ./cmd/kuramai
    )
  else
    local src_cred="${repo_root}/cmd/kuramai/creds_default.go"
    local dst_cred="${repo_root}/cliproto/testdata/plain_creds.go"
    [[ -f "$src_cred" ]] || die "missing $src_cred"
    [[ -f "$dst_cred" ]] || die "missing $dst_cred"
    printf '{"Replace":{"%s":"%s"}}\n' "$src_cred" "$dst_cred" > "$run_dir/overlay.json"
    (
      cd "$repo_root"
      go build -overlay="$run_dir/overlay.json" -ldflags "-X main.version=${expected_version}" -o "$bin_path" ./cmd/kuramai
    )
  fi

  local localappdata="$run_dir/appdata"
  local data_dir="$localappdata/kuramai"

  if [[ "$do_seed" == "true" ]]; then
    (
      cd "$repo_root"
      LOCALAPPDATA="$localappdata" go run ./cmd/seed --env local --out "$data_dir/test.db" --today "$today"
    ) > "$run_dir/seed.log"
  fi

  acquire_run_lock "$run_id" || die "cannot lock the run ID: $run_id"
  owns_launch || die "another process replaced the run directory during launch: $run_dir"
  cat > "$run_dir/env.sh" <<EOF
RUN_ID=$(printf '%q' "$run_id")
REPO_ROOT=$(printf '%q' "$repo_root")
RUN_DIR=$(printf '%q' "$run_dir")
EVIDENCE_DIR=$(printf '%q' "$evidence_dir")
EVIDENCE_DIR_ID=$(printf '%q' "$evidence_dir_id")
LOCALAPPDATA=$(printf '%q' "$localappdata")
KURAMAI_DATA_DIR=$(printf '%q' "$data_dir")
KURAMAI_BIN=$(printf '%q' "$bin_path")
EXPECTED_VERSION=$(printf '%q' "$expected_version")
BUILD_MODE=$(printf '%q' "$build_mode")
SEEDED=$(printf '%q' "$do_seed")
SEED_TODAY=$(printf '%q' "$today")
EOF
  printf '%s\n' "$LAUNCH_NONCE" > "$run_dir/$RUN_MARKER"
  LAUNCH_RUN_DIR=""
  LAUNCH_NEW_EVIDENCE_DIR=""
  rm -f "$LAUNCH_TOKEN"
  release_run_lock

  printf 'READY\n'
  printf 'RUN_DIR=%s\n' "$run_dir"
  printf 'EVIDENCE_DIR=%s\n' "$evidence_dir"
  printf 'KURAMAI_BIN=%s\n' "$bin_path"
  printf 'KURAMAI_DATA_DIR=%s\n' "$data_dir"
  printf 'EXPECTED_VERSION=%s\n' "$expected_version"
  printf 'BUILD_MODE=%s\n' "$build_mode"
  if [[ "$do_seed" == "true" ]]; then
    printf 'SEED_SUMMARY=%s\n' "$(cat "$run_dir/seed.log")"
  fi
}

cmd_r2_start() {
  require_cmd python3
  require_cmd curl

  local run_dir=""
  local bucket="verify-bucket"
  local access_key="verify-access-key"

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --run-dir)
        run_dir="${2:-}"
        shift 2
        ;;
      --bucket)
        bucket="${2:-}"
        shift 2
        ;;
      --access-key)
        access_key="${2:-}"
        shift 2
        ;;
      *)
        die "unknown r2-start flag: $1"
        ;;
    esac
  done

  load_env "$run_dir"

  if [[ -f "$RUN_DIR/r2.pid" ]]; then
    local existing_pid
    existing_pid="$(cat "$RUN_DIR/r2.pid")"
    if kill -0 "$existing_pid" 2>/dev/null; then
      die "local R2 server already running for this run (pid=$existing_pid)"
    fi
    rm -f "$RUN_DIR/r2.pid" "$RUN_DIR/r2.url"
  fi

  rm -f "$RUN_DIR/r2.url"
  nohup python3 "$SCRIPT_DIR/r2fake_server.py" \
    --bucket "$bucket" \
    --access-key "$access_key" \
    --state-dir "$RUN_DIR/r2-objects" \
    --ready-file "$RUN_DIR/r2.url" \
    >"$RUN_DIR/r2.log" 2>&1 </dev/null &
  local pid=$!
  printf '%s\n' "$pid" > "$RUN_DIR/r2.pid"
  printf '%s\n' "$bucket" > "$RUN_DIR/r2.bucket"
  printf '%s\n' "$access_key" > "$RUN_DIR/r2.access_key"

  local waited=0
  while [[ ! -s "$RUN_DIR/r2.url" && "$waited" -lt 50 ]]; do
    kill -0 "$pid" 2>/dev/null || die "local R2 server exited early; see $RUN_DIR/r2.log"
    sleep 0.1
    waited=$((waited + 1))
  done
  [[ -s "$RUN_DIR/r2.url" ]] || die "timed out waiting for local R2 server ready file"

  local url
  url="$(cat "$RUN_DIR/r2.url")"
  local health
  health="$(curl -fsS "${url}/_health")"
  [[ "$health" == "ok" ]] || die "unexpected R2 health response: $health"

  printf 'R2_READY\n'
  printf 'R2_URL=%s\n' "$url"
  printf 'R2_BUCKET=%s\n' "$bucket"
  printf 'R2_ACCESS_KEY=%s\n' "$access_key"
  printf 'R2_PID=%s\n' "$pid"
}

cmd_r2_stop() {
  local run_dir=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --run-dir)
        run_dir="${2:-}"
        shift 2
        ;;
      *)
        die "unknown r2-stop flag: $1"
        ;;
    esac
  done

  load_env "$run_dir"

  if [[ ! -f "$RUN_DIR/r2.pid" ]]; then
    printf 'R2_STOPPED (not running)\n'
    return 0
  fi

  local pid
  pid="$(cat "$RUN_DIR/r2.pid")"
  if [[ "$pid" =~ ^[0-9]+$ ]] && kill -0 "$pid" 2>/dev/null; then
    local cmdline=""
    cmdline="$(ps -p "$pid" -o args= 2>/dev/null || true)"
    if [[ "$cmdline" == *"$RUN_DIR"* ]]; then
      kill "$pid" 2>/dev/null || true
      local i=0
      while kill -0 "$pid" 2>/dev/null && [[ "$i" -lt 30 ]]; do
        sleep 0.1
        i=$((i + 1))
      done
      if kill -0 "$pid" 2>/dev/null; then
        kill -9 "$pid" 2>/dev/null || true
      fi
    else
      die "refusing to kill pid $pid: command line does not match $RUN_DIR"
    fi
  fi
  rm -f "$RUN_DIR/r2.pid" "$RUN_DIR/r2.url"
  printf 'R2_STOPPED\n'
}

cmd_doctor() {
  require_cmd jq
  require_cmd python3

  local run_dir=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --run-dir)
        run_dir="${2:-}"
        shift 2
        ;;
      *)
        die "unknown doctor flag: $1"
        ;;
    esac
  done

  load_env "$run_dir"

  [[ "$LOCALAPPDATA" == "$RUN_DIR"/* ]] || die "LOCALAPPDATA is not isolated inside RUN_DIR: $LOCALAPPDATA"
  require_pinned_evidence
  require_isolated_evidence "$RUN_DIR" "$EVIDENCE_DIR"
  [[ -x "$KURAMAI_BIN" ]] || die "binary not executable: $KURAMAI_BIN"

  local ver_json
  ver_json="$(LOCALAPPDATA="$LOCALAPPDATA" "$KURAMAI_BIN" version --json)"
  local got_outcome got_ver
  require_protocol_v2 "version --json" "$ver_json"
  got_outcome="$(printf '%s' "$ver_json" | jq -r '.outcome')"
  got_ver="$(printf '%s' "$ver_json" | jq -r '.data.version')"
  [[ "$got_outcome" == "ok" ]] || die "version outcome != ok: $ver_json"
  [[ "$got_ver" == "$EXPECTED_VERSION" ]] || die "version mismatch: got $got_ver want $EXPECTED_VERSION"

  local status_json
  status_json="$(LOCALAPPDATA="$LOCALAPPDATA" "$KURAMAI_BIN" status --env test --json)"
  local st_outcome st_env ledger_ver paired sync_status
  require_protocol_v2 "status --env test --json" "$status_json"
  st_outcome="$(printf '%s' "$status_json" | jq -r '.outcome')"
  st_env="$(printf '%s' "$status_json" | jq -r '.data.env')"
  ledger_ver="$(printf '%s' "$status_json" | jq -r '.data.ledger_version')"
  paired="$(printf '%s' "$status_json" | jq -r '.data.paired')"
  sync_status="$(printf '%s' "$status_json" | jq -r '.data.sync_status')"
  [[ "$st_outcome" == "ok" && "$st_env" == "test" ]] || die "unexpected status output: $status_json"

  local r2_state="not-started"
  if [[ -f "$RUN_DIR/r2.pid" ]]; then
    local pid url
    pid="$(cat "$RUN_DIR/r2.pid")"
    url="$(cat "$RUN_DIR/r2.url" 2>/dev/null || true)"
    kill -0 "$pid" 2>/dev/null || die "R2 server pid $pid is not alive"
    [[ -n "$url" ]] || die "R2 url file missing"
    require_cmd curl
    [[ "$(curl -fsS "${url}/_health")" == "ok" ]] || die "R2 server health check failed at $url"
    r2_state="up (${url}, pid=${pid})"
  fi

  printf 'DOCTOR_OK\n'
  printf 'VERSION=%s\n' "$got_ver"
  printf 'PROTOCOL_VERSION=%s\n' "$EXPECTED_PROTOCOL_VERSION"
  printf 'BUILD_MODE=%s\n' "$BUILD_MODE"
  printf 'ENV=%s\n' "$st_env"
  printf 'LEDGER_VERSION=%s\n' "$ledger_ver"
  printf 'PAIRED=%s\n' "$paired"
  printf 'SYNC_STATUS=%s\n' "$sync_status"
  printf 'DATA_DIR=%s\n' "$KURAMAI_DATA_DIR"
  printf 'EVIDENCE_DIR=%s\n' "$EVIDENCE_DIR"
  printf 'R2=%s\n' "$r2_state"
}

cmd_drive() {
  require_cmd python3

  local run_dir=""
  local label=""
  local stdin_file="/dev/null"
  local has_stdin_file="false"

  while [[ $# -gt 0 ]]; do
    case "$1" in
      --run-dir)
        run_dir="${2:-}"
        shift 2
        ;;
      --label)
        label="${2:-}"
        shift 2
        ;;
      --stdin-file)
        stdin_file="${2:-}"
        has_stdin_file="true"
        shift 2
        ;;
      --)
        shift
        break
        ;;
      *)
        die "unknown drive flag before --: $1"
        ;;
    esac
  done

  load_env "$run_dir"
  [[ -n "$label" ]] || die "--label is required"
  matches_ascii "$label" '^[A-Za-z0-9_][A-Za-z0-9_.-]*$' || die "--label must match [A-Za-z0-9_][A-Za-z0-9_.-]*: $label"
  [[ $# -gt 0 ]] || die "missing kuramai command arguments after --"
  if [[ "$has_stdin_file" == "true" ]]; then
    [[ -f "$stdin_file" && -r "$stdin_file" ]] || die "--stdin-file is not a readable regular file: $stdin_file"
  fi

  local prev=""
  for arg in "$@"; do
    if [[ "$arg" == "--env=prod" || "$arg" == "-env=prod" ]]; then
      die "refusing to drive --env prod during verification"
    fi
    if [[ ( "$prev" == "--env" || "$prev" == "-env" ) && "$arg" == "prod" ]]; then
      die "refusing to drive --env prod during verification"
    fi
    prev="$arg"
  done

  require_pinned_evidence
  local target
  for target in "$EVIDENCE_DIR/${label}.txt" "$EVIDENCE_DIR/${label}.json"; do
    [[ -L "$target" || ! -d "$target" ]] || die "evidence path is a directory: $target"
  done
  local out_tmp err_tmp
  out_tmp="$(mktemp "$RUN_DIR/drive-out.XXXXXX")"
  err_tmp="$(mktemp "$RUN_DIR/drive-err.XXXXXX")"

  local rc=0
  LOCALAPPDATA="$LOCALAPPDATA" "$KURAMAI_BIN" "$@" <"$stdin_file" >"$out_tmp" 2>"$err_tmp" || rc=$?

  local write_rc=0
  {
    printf 'timestamp=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
    printf 'run_id=%s\n' "$RUN_ID"
    printf 'command=%s' "$KURAMAI_BIN"
    printf ' %q' "$@"
    printf '\n'
    printf 'exit_code=%d\n' "$rc"
  } | python3 -E "$SCRIPT_DIR/evidence.py" write-transcript "$EVIDENCE_DIR" "$EVIDENCE_DIR_ID" "$label" "$out_tmp" "$err_tmp" || write_rc=$?

  cat "$out_tmp"
  cat "$err_tmp" >&2
  rm -f "$out_tmp" "$err_tmp"
  [[ "$write_rc" -eq 0 ]] || die "kuramai exited $rc, but its evidence was not written: $EVIDENCE_DIR/${label}.txt"
  return "$rc"
}

cmd_screens() {
  require_cmd go
  require_cmd python3

  local run_dir=""
  local pattern=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --run-dir)
        run_dir="${2:-}"
        shift 2
        ;;
      --pattern)
        pattern="${2:-}"
        shift 2
        ;;
      *)
        die "unknown screens flag: $1"
        ;;
    esac
  done

  load_env "$run_dir"
  require_pinned_evidence
  local out_dir="$EVIDENCE_DIR/screens"
  mkdir -p "$out_dir"

  local run_regex="TestScreenCheck"
  if [[ -n "$pattern" ]]; then
    run_regex="TestScreenCheck/${pattern}"
  fi

  local log_file="$EVIDENCE_DIR/screens-test.log"
  if [[ -d /dev/shm && -w /dev/shm ]]; then
    mkdir -p /dev/shm/kuramai-test-tmp
    (
      cd "$REPO_ROOT"
      GOTMPDIR=/tmp TMPDIR=/dev/shm/kuramai-test-tmp KURAMAI_SCREENS="$out_dir" \
        go test -v ./app/ios -run "$run_regex"
    ) | tee "$log_file"
  else
    (
      cd "$REPO_ROOT"
      KURAMAI_SCREENS="$out_dir" go test -v ./app/ios -run "$run_regex"
    ) | tee "$log_file"
  fi

  local count
  count="$(find "$out_dir" -maxdepth 1 -name '*.png' -size +0c | wc -l)"
  [[ "$count" -gt 0 ]] || die "no non-empty PNG files produced in $out_dir"
  printf 'SCREENS_OK count=%s dir=%s\n' "$count" "$out_dir"
}

cmd_cleanup() {
  require_cmd python3

  local run_dir=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --run-dir)
        run_dir="${2:-}"
        shift 2
        ;;
      *)
        die "unknown cleanup flag: $1"
        ;;
    esac
  done

  [[ -n "$run_dir" ]] || die "--run-dir is required"
  case "$run_dir" in
    *..*|/tmp/kuramai-verify-evidence-*|/tmp/kuramai-verify-lock-*)
      die "refusing to clean unexpected directory: $run_dir"
      ;;
  esac
  matches_ascii "$run_dir" '^/tmp/kuramai-verify-[A-Za-z0-9][A-Za-z0-9_.-]*$' || die "refusing to clean unexpected directory: $run_dir"
  [[ ! -L "$run_dir" ]] || die "refusing to clean a symbolic link: $run_dir"
  [[ -f "$run_dir/$RUN_MARKER" ]] || die "refusing to clean a directory without a completed launch: $run_dir"
  local requested_run
  requested_run="$(cat "$run_dir/$RUN_MARKER")"

  acquire_run_lock "${run_dir#/tmp/kuramai-verify-}" || die "cannot lock the run directory: $run_dir"
  [[ -f "$run_dir/$RUN_MARKER" && "$(cat "$run_dir/$RUN_MARKER")" == "$requested_run" ]] \
    || die "another process cleaned or relaunched the run directory: $run_dir"
  load_env "$run_dir"
  [[ "$RUN_DIR" == "$run_dir" ]] || die "refusing to clean $run_dir: its env.sh belongs to $RUN_DIR"
  if [[ -f "$run_dir/r2.pid" ]]; then
    cmd_r2_stop --run-dir "$run_dir"
  fi
  require_isolated_evidence "$run_dir" "$EVIDENCE_DIR"
  detach_and_delete_locked_run_dir "$run_dir" || die "failed to remove $run_dir (or its renamed copy $run_dir.removing.$$)"

  printf 'CLEANUP_OK removed=%s\n' "$run_dir"
  require_pinned_evidence
  printf 'EVIDENCE_PRESERVED=%s\n' "$EVIDENCE_DIR"
}

main() {
  local sub="${1:-}"
  [[ -n "$sub" ]] || die "usage: $0 <launch|doctor|drive|r2-start|r2-stop|screens|cleanup> [args...]"
  shift
  trap on_exit EXIT
  case "$sub" in
    launch) cmd_launch "$@" ;;
    doctor) cmd_doctor "$@" ;;
    drive) cmd_drive "$@" ;;
    r2-start) cmd_r2_start "$@" ;;
    r2-stop) cmd_r2_stop "$@" ;;
    screens) cmd_screens "$@" ;;
    cleanup) cmd_cleanup "$@" ;;
    *) die "unknown subcommand: $sub" ;;
  esac
}

main "$@"
