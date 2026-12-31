#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

die() {
  printf 'ERROR: %s\n' "$*" >&2
  exit 1
}

require_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "missing required command: $1"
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

  local run_id=""
  local do_seed="false"
  local today="2026-11-12"
  local evidence_dir=""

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
  if [[ -z "$evidence_dir" ]]; then
    evidence_dir="/tmp/kuramai-verify-evidence-${run_id}"
  fi

  local repo_root
  repo_root="$(git rev-parse --show-toplevel)"
  local run_dir="/tmp/kuramai-verify-${run_id}"

  case "$evidence_dir" in
    "$run_dir"|"$run_dir"/*)
      die "--evidence-dir must be outside --run-dir so cleanup preserves proof artifacts"
      ;;
  esac

  mkdir -p "$run_dir/bin" "$run_dir/appdata/kuramai" "$evidence_dir"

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

  cat > "$run_dir/env.sh" <<EOF
RUN_ID=$(printf '%q' "$run_id")
REPO_ROOT=$(printf '%q' "$repo_root")
RUN_DIR=$(printf '%q' "$run_dir")
EVIDENCE_DIR=$(printf '%q' "$evidence_dir")
LOCALAPPDATA=$(printf '%q' "$localappdata")
KURAMAI_DATA_DIR=$(printf '%q' "$data_dir")
KURAMAI_BIN=$(printf '%q' "$bin_path")
EXPECTED_VERSION=$(printf '%q' "$expected_version")
BUILD_MODE=$(printf '%q' "$build_mode")
SEEDED=$(printf '%q' "$do_seed")
SEED_TODAY=$(printf '%q' "$today")
EOF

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
  case "$EVIDENCE_DIR" in
    "$RUN_DIR"|"$RUN_DIR"/*)
      die "EVIDENCE_DIR is inside RUN_DIR and would be lost on cleanup: $EVIDENCE_DIR"
      ;;
  esac
  [[ -x "$KURAMAI_BIN" ]] || die "binary not executable: $KURAMAI_BIN"

  local ver_json
  ver_json="$(LOCALAPPDATA="$LOCALAPPDATA" "$KURAMAI_BIN" version --json)"
  local got_outcome got_ver
  got_outcome="$(printf '%s' "$ver_json" | jq -r '.outcome')"
  got_ver="$(printf '%s' "$ver_json" | jq -r '.data.version')"
  [[ "$got_outcome" == "ok" ]] || die "version outcome != ok: $ver_json"
  [[ "$got_ver" == "$EXPECTED_VERSION" ]] || die "version mismatch: got $got_ver want $EXPECTED_VERSION"

  local status_json
  status_json="$(LOCALAPPDATA="$LOCALAPPDATA" "$KURAMAI_BIN" status --env test --json)"
  local st_outcome st_env ledger_ver paired sync_status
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
  local run_dir=""
  local label=""
  local stdin_file=""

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
  [[ $# -gt 0 ]] || die "missing kuramai command arguments after --"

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

  mkdir -p "$EVIDENCE_DIR"
  local out_tmp err_tmp
  out_tmp="$(mktemp "$RUN_DIR/drive-out.XXXXXX")"
  err_tmp="$(mktemp "$RUN_DIR/drive-err.XXXXXX")"

  local rc=0
  if [[ -n "$stdin_file" ]]; then
    LOCALAPPDATA="$LOCALAPPDATA" "$KURAMAI_BIN" "$@" <"$stdin_file" >"$out_tmp" 2>"$err_tmp" || rc=$?
  else
    LOCALAPPDATA="$LOCALAPPDATA" "$KURAMAI_BIN" "$@" >"$out_tmp" 2>"$err_tmp" || rc=$?
  fi

  local transcript="$EVIDENCE_DIR/${label}.txt"
  {
    printf 'timestamp=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
    printf 'run_id=%s\n' "$RUN_ID"
    printf 'command=%s' "$KURAMAI_BIN"
    for arg in "$@"; do
      printf ' %q' "$arg"
    done
    printf '\n'
    printf 'exit_code=%d\n' "$rc"
    printf -- '--- stdout ---\n'
    cat "$out_tmp"
    printf -- '--- stderr ---\n'
    cat "$err_tmp"
  } > "$transcript"

  if command -v jq >/dev/null 2>&1 && [[ -s "$out_tmp" ]] && jq -e . "$out_tmp" >/dev/null 2>&1; then
    cp "$out_tmp" "$EVIDENCE_DIR/${label}.json"
  fi

  cat "$out_tmp"
  cat "$err_tmp" >&2
  rm -f "$out_tmp" "$err_tmp"
  return "$rc"
}

cmd_screens() {
  require_cmd go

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
    /tmp/kuramai-verify-*)
      ;;
    *)
      die "refusing to clean unexpected directory: $run_dir"
      ;;
  esac

  local preserved_evidence=""
  if [[ -f "$run_dir/env.sh" ]]; then
    load_env "$run_dir"
    preserved_evidence="$EVIDENCE_DIR"
    if [[ -f "$run_dir/r2.pid" ]]; then
      cmd_r2_stop --run-dir "$run_dir"
    fi
  fi

  rm -rf "$run_dir"
  [[ ! -e "$run_dir" ]] || die "failed to remove $run_dir"

  printf 'CLEANUP_OK removed=%s\n' "$run_dir"
  if [[ -n "$preserved_evidence" ]]; then
    [[ -d "$preserved_evidence" ]] || die "evidence directory missing after cleanup: $preserved_evidence"
    printf 'EVIDENCE_PRESERVED=%s\n' "$preserved_evidence"
  fi
}

main() {
  local sub="${1:-}"
  [[ -n "$sub" ]] || die "usage: $0 <launch|doctor|drive|r2-start|r2-stop|screens|cleanup> [args...]"
  shift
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
