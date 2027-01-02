#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(dirname "${BASH_SOURCE[0]}")"
EXPECTED_PROTOCOL_VERSION=2
RUN_MARKER=".kuramai-verify-run"
MAX_SOCKET_PATH=103
MYGO_LISTEN_TEMP=".ma4294967295/s"
RUN_LOCK_TENTHS=100
GUI_LOCK_TENTHS=600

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
HELD_GUI_LOCK=""
RUN_NONCE=""
GUI_PENDING="false"
GUI_PENDING_PID=""
GUI_PENDING_SOCKDIR=""
GUI_PENDING_SOCKDIR_ID=""
GUI_PENDING_SESSION=""
GUI_PENDING_SHOT=""

make_lock_dir() {
  local lock="$1" tenths="$2"
  until mkdir -m 0700 "$lock" 2>/dev/null; do
    [[ "$tenths" -gt 0 && -d "$(dirname "$lock")" ]] || return 1
    sleep 0.1
    tenths=$((tenths - 1))
  done
}

acquire_run_lock() {
  local lock="/tmp/kuramai-verify-lock-$1"
  [[ "$HELD_LOCK" != "$lock" ]] || return 0
  if ! make_lock_dir "$lock" "$RUN_LOCK_TENTHS"; then
    printf 'ERROR: timed out waiting for the run lock. If no launch, gui-start, gui-stop, or cleanup of this run is active, remove it with rmdir: %s\n' "$lock" >&2
    return 1
  fi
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
  trap '' INT TERM HUP
  [[ -z "$GUI_PENDING_SHOT" ]] || rm -f "$GUI_PENDING_SHOT" || true
  release_gui_lock || true
  rollback_launch || true
  rollback_gui_start || true
  release_run_lock || true
}

require_run_dir() {
  local run_dir="$1"
  [[ -n "$run_dir" ]] || die "--run-dir is required"
  case "$run_dir" in
    *..*|/tmp/kuramai-verify-evidence-*|/tmp/kuramai-verify-lock-*)
      die "not a run directory: $run_dir"
      ;;
  esac
  matches_ascii "$run_dir" '^/tmp/kuramai-verify-[A-Za-z0-9][A-Za-z0-9_.-]*$' \
    || die "--run-dir must be the RUN_DIR that launch printed, /tmp/kuramai-verify-<run-id>: $run_dir"
  [[ ! -L "$run_dir" ]] || die "run directory is a symbolic link: $run_dir"
  [[ -d "$run_dir" ]] || die "run directory not found: $run_dir"
  [[ -f "$run_dir/$RUN_MARKER" && ! -L "$run_dir/$RUN_MARKER" ]] \
    || die "run directory has no completed launch: $run_dir"
}

load_env() {
  local run_dir="$1"
  require_run_dir "$run_dir"
  [[ -f "$run_dir/env.sh" && ! -L "$run_dir/env.sh" ]] \
    || die "run environment is missing or a symbolic link: $run_dir/env.sh"
  RUN_NONCE="$(cat "$run_dir/$RUN_MARKER")"
  RUN_DIR=""
  RUN_ID=""
  source "$run_dir/env.sh"
  [[ "$RUN_DIR" == "$run_dir" && "/tmp/kuramai-verify-$RUN_ID" == "$run_dir" ]] \
    || die "$run_dir/env.sh belongs to another run: $RUN_DIR"
}

is_same_run() {
  [[ -n "$RUN_NONCE" && "$(cat "$RUN_DIR/$RUN_MARKER" 2>/dev/null)" == "$RUN_NONCE" ]]
}

lock_loaded_run() {
  acquire_run_lock "$RUN_ID" || die "cannot lock the run ID: $RUN_ID"
  is_same_run || die "another process cleaned or relaunched the run directory: $RUN_DIR"
}

acquire_gui_lock() {
  local lock="$RUN_DIR/gui-session.lock"
  make_lock_dir "$lock" "$GUI_LOCK_TENTHS" \
    || die "timed out waiting for the GUI session lock. If no gui-drive or doctor of this run is active, remove it with rmdir: $lock"
  HELD_GUI_LOCK="$lock"
}

release_gui_lock() {
  [[ -n "$HELD_GUI_LOCK" ]] || return 0
  ! is_same_run || rmdir "$HELD_GUI_LOCK" || true
  HELD_GUI_LOCK=""
}

require_evidence_label() {
  local label="$1"
  [[ -n "$label" ]] || die "--label is required"
  matches_ascii "$label" '^[A-Za-z0-9_][A-Za-z0-9_.-]*$' || die "--label must match [A-Za-z0-9_][A-Za-z0-9_.-]*: $label"
}

run_with_transcript() {
  local label="$1" stdin_file="$2"
  shift 2
  local target
  for target in "$EVIDENCE_DIR/${label}.txt" "$EVIDENCE_DIR/${label}.json"; do
    [[ -L "$target" || ! -d "$target" ]] || die "evidence path is a directory: $target"
  done
  local out_tmp err_tmp
  out_tmp="$(mktemp "$RUN_DIR/drive-out.XXXXXX")"
  err_tmp="$(mktemp "$RUN_DIR/drive-err.XXXXXX")"

  local rc=0
  "$@" <"$stdin_file" >"$out_tmp" 2>"$err_tmp" || rc=$?

  local write_rc=0
  {
    printf 'timestamp=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
    printf 'run_id=%s\n' "$RUN_ID"
    printf 'command=%s' "$1"
    printf ' %q' "${@:2}"
    printf '\n'
    printf 'exit_code=%d\n' "$rc"
  } | python3 -E "$SCRIPT_DIR/evidence.py" write-transcript "$EVIDENCE_DIR" "$EVIDENCE_DIR_ID" "$label" "$out_tmp" "$err_tmp" || write_rc=$?

  cat "$out_tmp"
  cat "$err_tmp" >&2
  rm -f "$out_tmp" "$err_tmp"
  [[ "$write_rc" -eq 0 ]] || die "$(basename "$1") exited $rc, but its evidence was not written: $EVIDENCE_DIR/${label}.txt"
  return "$rc"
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

gui_app_package() {
  case "$1" in
    ios) printf './app/ios\n' ;;
    *) die "unknown GUI app: $1 (supported: ios)" ;;
  esac
}

export_gui_env() {
  case "$(uname -s)" in
    Darwin) export HOME="$RUN_DIR/gui-home" ;;
    MINGW*|MSYS*|CYGWIN*) export LOCALAPPDATA="$RUN_DIR/gui-xdg/localappdata" ;;
    *) export XDG_CACHE_HOME="$RUN_DIR/gui-xdg/cache" ;;
  esac
}

gui_cache_dir() {
  (
    export_gui_env
    case "$(uname -s)" in
      Darwin) printf '%s\n' "$HOME/Library/Caches" ;;
      MINGW*|MSYS*|CYGWIN*) printf '%s\n' "$LOCALAPPDATA" ;;
      *) printf '%s\n' "$XDG_CACHE_HOME" ;;
    esac
  )
}

random_hex16() {
  od -An -N8 -tx1 /dev/urandom | tr -d ' \n'
}

gui_record() {
  [[ ! -f "$RUN_DIR/$1" ]] || cat "$RUN_DIR/$1"
}

gui_meta() {
  [[ ! -f "$RUN_DIR/gui.meta" ]] || sed -n "s/^$1=//p" "$RUN_DIR/gui.meta"
}

automation() {
  local session="$1" sub="$2"
  shift 2
  (
    export_gui_env
    exec "$RUN_DIR/bin/mygo-automation" "$sub" --session "$session" "$@"
  )
}

process_info() {
  local pid="$1" field="$2"
  if [[ ! -r /proc/self/stat ]]; then
    case "$field" in
      argv0) LC_ALL=C ps -p "$pid" -o args= 2>/dev/null || true ;;
      state) LC_ALL=C ps -p "$pid" -o stat= 2>/dev/null || true ;;
      start) LC_ALL=C ps -p "$pid" -o lstart= 2>/dev/null || true ;;
    esac
    return 0
  fi
  local raw=""
  if [[ "$field" == "argv0" ]]; then
    { IFS= read -r -d '' raw <"/proc/$pid/cmdline"; } 2>/dev/null || true
    printf '%s\n' "$raw"
    return 0
  fi
  local stat_fields
  { IFS= read -r raw <"/proc/$pid/stat"; } 2>/dev/null || true
  read -r -a stat_fields <<<"${raw##*) }"
  case "$field" in
    state) printf '%s\n' "${stat_fields[0]:-}" ;;
    start) printf '%s\n' "${stat_fields[19]:-}" ;;
  esac
}

process_is_alive() {
  [[ "$1" =~ ^[1-9][0-9]*$ ]] && kill -0 "$1" 2>/dev/null && [[ "$(process_info "$1" state)" != Z* ]]
}

is_gui_process() {
  local pid="$1" exe start
  exe="$(gui_meta exe)"
  start="$(gui_meta start)"
  process_is_alive "$pid" \
    && [[ -n "$exe" && -n "$start" && "$(gui_meta pid)" == "$pid" ]] \
    && [[ "$(process_info "$pid" start)" == "$start" && "$(process_info "$pid" argv0)" == "$exe" ]]
}

require_running_gui() {
  [[ -f "$RUN_DIR/gui.pid" ]] || die "GUI is not running for this run, start it with gui-start"
  local pid sock session
  pid="$(gui_record gui.pid)"
  sock="$(gui_record gui.sock)"
  session="$(gui_record gui.session)"
  is_gui_process "$pid" || die "GUI pid $pid is not alive or is not the process that gui-start recorded; see $RUN_DIR/gui.log"
  [[ -e "$sock" ]] || die "GUI socket is missing: $sock"
  matches_ascii "$session" '^k-[0-9a-f]{16}$' || die "GUI session is not one that gui-start recorded: $session"
}

require_gui_answers() {
  local sock session session_file session_sock
  sock="$(gui_record gui.sock)"
  session="$(gui_record gui.session)"
  session_file="$(gui_cache_dir)/mygo/automation/$session.json"
  session_sock="$(jq -r '.socket' "$session_file")" || die "GUI session file is missing or damaged: $session_file"
  if command -v cygpath >/dev/null 2>&1; then
    session_sock="$(cygpath -u "$session_sock")"
  fi
  [[ "$session_sock" == "$sock" ]] || die "GUI session $session is attached to $session_sock, want $sock"
  automation "$session" windows >/dev/null || die "GUI does not answer on $sock"
}

remove_gui_sockdir() {
  local sockdir="$1" dir_id="$2"
  if ! matches_ascii "$sockdir" '^/tmp/kvg-[A-Za-z0-9]+$' || [[ -L "$sockdir" ]]; then
    printf 'ERROR: refusing to remove unexpected GUI socket directory: %s\n' "$sockdir" >&2
    return 1
  fi
  [[ -e "$sockdir" ]] || return 0
  python3 -E "$SCRIPT_DIR/evidence.py" remove-sockdir "$sockdir" "$dir_id" "$RUN_NONCE"
}

wait_for_gui_exit() {
  local pid="$1" start="$2" tenths="$3" now
  while process_is_alive "$pid"; do
    now="$(process_info "$pid" start)"
    [[ -z "$now" || "$now" == "$start" ]] || return 0
    [[ "$tenths" -gt 0 ]] || return 1
    sleep 0.1
    tenths=$((tenths - 1))
  done
}

has_gui_state() {
  local name
  for name in gui.pid gui.meta gui.sockdir gui.sockmeta gui.session; do
    [[ ! -f "$RUN_DIR/$name" ]] || return 0
  done
  return 1
}

refuse_gui_signal() {
  printf 'ERROR: refusing to signal pid %s: it is alive, but its executable and start time do not match %s/gui.meta\n' "$1" "$RUN_DIR" >&2
}

stop_recorded_gui() {
  has_gui_state || return 0
  local pid meta_pid start session sockdir
  pid="$(gui_record gui.pid)"
  meta_pid="$(gui_meta pid)"
  start="$(gui_meta start)"
  session="$(gui_record gui.session)"
  sockdir="$(gui_record gui.sockdir)"
  pid="${pid:-$meta_pid}"

  if process_is_alive "$pid" && ! is_gui_process "$pid"; then
    refuse_gui_signal "$pid"
    return 1
  fi
  if [[ "$pid" != "$meta_pid" ]] && process_is_alive "$meta_pid"; then
    printf 'ERROR: %s/gui.pid names pid %s, but gui.meta records the live pid %s\n' "$RUN_DIR" "$pid" "$meta_pid" >&2
    return 1
  fi
  if [[ -n "$session" ]]; then
    automation "$session" close >/dev/null 2>&1 || true
  fi
  if is_gui_process "$pid"; then
    kill "$pid" 2>/dev/null || true
    if ! wait_for_gui_exit "$pid" "$start" 50; then
      if ! is_gui_process "$pid"; then
        refuse_gui_signal "$pid"
        return 1
      fi
      kill -9 "$pid" 2>/dev/null || true
      if ! wait_for_gui_exit "$pid" "$start" 20; then
        printf 'ERROR: GUI pid %s survived SIGKILL\n' "$pid" >&2
        return 1
      fi
    fi
  fi
  rm -f "$RUN_DIR/gui.pid" "$RUN_DIR/gui.meta" "$RUN_DIR/gui.session"
  if [[ -n "$sockdir" ]]; then
    remove_gui_sockdir "$sockdir" "$(gui_record gui.sockmeta)" || return 1
  fi
  rm -f "$RUN_DIR/gui.sock" "$RUN_DIR/gui.sockdir" "$RUN_DIR/gui.sockmeta" "$RUN_DIR/gui.app"
}

is_running_child() {
  [[ -n "$1" && $'\n'"$(jobs -pr)"$'\n' == *$'\n'"$1"$'\n'* ]]
}

rollback_gui_start() {
  [[ "$GUI_PENDING" == "true" ]] || return 0
  GUI_PENDING="false"
  local tenths=50
  if is_running_child "$GUI_PENDING_PID"; then
    kill "$GUI_PENDING_PID" 2>/dev/null || true
    while is_running_child "$GUI_PENDING_PID" && [[ "$tenths" -gt 0 ]]; do
      sleep 0.1
      tenths=$((tenths - 1))
    done
    ! is_running_child "$GUI_PENDING_PID" || kill -9 "$GUI_PENDING_PID" 2>/dev/null || true
    wait "$GUI_PENDING_PID" 2>/dev/null || true
  fi
  if [[ -n "$GUI_PENDING_SESSION" ]]; then
    automation "$GUI_PENDING_SESSION" close >/dev/null 2>&1 || true
  fi
  rm -f "$RUN_DIR/gui.pid" "$RUN_DIR/gui.meta" "$RUN_DIR/gui.session" || true
  if [[ -n "$GUI_PENDING_SOCKDIR_ID" ]]; then
    remove_gui_sockdir "$GUI_PENDING_SOCKDIR" "$GUI_PENDING_SOCKDIR_ID" || return 1
  elif [[ -n "$GUI_PENDING_SOCKDIR" ]]; then
    rmdir "$GUI_PENDING_SOCKDIR" || return 1
  fi
  rm -f "$RUN_DIR/gui.sock" "$RUN_DIR/gui.sockdir" "$RUN_DIR/gui.sockmeta" "$RUN_DIR/gui.app" || true
}

build_gui_binary() {
  local output="$1" partial="$1.partial.$$"
  shift
  [[ ! -x "$output" ]] || return 0
  (cd "$REPO_ROOT" && go build -buildvcs=false -o "$partial" "$@") || die "cannot build $output"
  if ! is_same_run; then
    rm -f "$partial"
    die "another process cleaned or relaunched the run directory: $RUN_DIR"
  fi
  if [[ "$(go env GOOS)" == "windows" ]]; then
    mv "$partial" "$output.exe"
  else
    mv "$partial" "$output"
  fi
}

share_native_libraries() {
  local link="$RUN_DIR/gui-xdg/cache/mygo/natives"
  local shared="${XDG_CACHE_HOME:-$HOME/.cache}/mygo/natives"
  [[ "$(go env GOOS)" == "linux" && ! -e "$link" && ! -L "$link" ]] || return 0
  if mkdir -p "$shared" 2>/dev/null && [[ -w "$shared" ]]; then
    mkdir -p "$(dirname "$link")"
    ln -s "$shared" "$link"
  fi
}

has_chinese_font() {
  [[ -n "$(XDG_CONFIG_HOME="$RUN_DIR/gui-xdg/config" XDG_CACHE_HOME="$RUN_DIR/gui-xdg/cache" fc-list :lang=zh 2>/dev/null)" ]]
}

ensure_chinese_font() {
  [[ "$(go env GOOS)" == "linux" ]] || return 0
  require_cmd fc-list
  ! has_chinese_font || return 0
  [[ -z "${FONTCONFIG_FILE:-}" ]] || die "FONTCONFIG_FILE has no Chinese font, so screenshots would be blank: $FONTCONFIG_FILE"

  local module fonts="$RUN_DIR/gui-xdg/fonts"
  module="$(cd "$REPO_ROOT" && go list -m -f '{{.Dir}}' github.com/go-text/typesetting-utils)"
  [[ -d "$module/opentype" ]] || die "no Chinese font: install one, or run go mod download so the module cache provides Noto CJK"
  mkdir -p "$fonts"
  ln -sfn "$module/opentype/common" "$fonts/common"
  ln -sfn "$module/opentype/collections" "$fonts/collections"
  cat > "$RUN_DIR/gui-xdg/fonts.conf" <<XML
<?xml version="1.0"?>
<!DOCTYPE fontconfig SYSTEM "urn:fontconfig:fonts.dtd">
<fontconfig>
  <dir>$fonts</dir>
  <dir>/usr/share/fonts</dir>
  <cachedir>$RUN_DIR/gui-xdg/cache/fontconfig</cachedir>
</fontconfig>
XML
  export FONTCONFIG_FILE="$RUN_DIR/gui-xdg/fonts.conf"
  has_chinese_font || die "no Chinese font (fc-list :lang=zh is empty), so screenshots would be blank"
}

gui_start_failed() {
  tail -n 20 "$RUN_DIR/gui.log" >&2 || true
  die "$1; see $RUN_DIR/gui.log"
}

cmd_gui_start() {
  require_cmd go
  require_cmd python3

  local run_dir=""
  local app="ios"
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --run-dir)
        run_dir="${2:-}"
        shift 2
        ;;
      --app)
        app="${2:-}"
        shift 2
        ;;
      *)
        die "unknown gui-start flag: $1"
        ;;
    esac
  done

  local package
  package="$(gui_app_package "$app")"
  load_env "$run_dir"
  require_pinned_evidence

  local app_bin="$RUN_DIR/bin/kuramai-${app}-e2e"
  build_gui_binary "$app_bin" -tags e2e "$package"
  build_gui_binary "$RUN_DIR/bin/mygo-automation" github.com/egoist/mygo/plugins/automation/cmd/mygo-automation

  lock_loaded_run
  if [[ -f "$RUN_DIR/gui.pid" ]] && is_gui_process "$(gui_record gui.pid)"; then
    die "GUI already running for this run (app=$(gui_record gui.app), pid=$(gui_record gui.pid))"
  fi
  stop_recorded_gui || die "cannot clear the previous GUI of this run"

  local xdg="$RUN_DIR/gui-xdg"
  (umask 077 && mkdir -p "$xdg/config" "$xdg/cache" "$xdg/runtime" "$(gui_cache_dir)")
  share_native_libraries
  ensure_chinese_font

  GUI_PENDING="true"
  GUI_PENDING_SOCKDIR="$(mktemp -d /tmp/kvg-XXXXXXXX)"
  local sock="$GUI_PENDING_SOCKDIR/a.sock"
  local listen_temp="$GUI_PENDING_SOCKDIR/$MYGO_LISTEN_TEMP"
  [[ "${#sock}" -le "$MAX_SOCKET_PATH" && "${#listen_temp}" -le "$MAX_SOCKET_PATH" ]] \
    || die "GUI socket path is longer than $MAX_SOCKET_PATH bytes: $listen_temp"
  GUI_PENDING_SOCKDIR_ID="$(python3 -E "$SCRIPT_DIR/evidence.py" mark-sockdir "$GUI_PENDING_SOCKDIR" "$RUN_NONCE")" \
    || die "cannot mark the GUI socket directory: $GUI_PENDING_SOCKDIR"
  printf '%s\n' "$GUI_PENDING_SOCKDIR_ID" > "$RUN_DIR/gui.sockmeta"
  printf '%s\n' "$GUI_PENDING_SOCKDIR" > "$RUN_DIR/gui.sockdir"
  printf '%s\n' "$sock" > "$RUN_DIR/gui.sock"
  printf '%s\n' "$app" > "$RUN_DIR/gui.app"

  (
    export_gui_env
    export KURAMAI_E2E_DATA_DIR="$KURAMAI_DATA_DIR" MYGO_AUTOMATION="$sock"
    export XDG_CONFIG_HOME="$xdg/config" XDG_CACHE_HOME="$xdg/cache" XDG_RUNTIME_DIR="$xdg/runtime"
    exec nohup "$app_bin"
  ) >"$RUN_DIR/gui.log" 2>&1 </dev/null &
  GUI_PENDING_PID=$!
  local pid="$GUI_PENDING_PID" start
  start="$(process_info "$pid" start)"
  [[ -n "$start" ]] || gui_start_failed "GUI exited early"
  printf 'pid=%s\nexe=%s\nstart=%s\n' "$pid" "$app_bin" "$start" > "$RUN_DIR/gui.meta.partial"
  mv "$RUN_DIR/gui.meta.partial" "$RUN_DIR/gui.meta"

  local waited=0
  while [[ ! -e "$sock" ]]; do
    is_running_child "$pid" || gui_start_failed "GUI exited early"
    [[ "$waited" -lt 150 ]] || gui_start_failed "timed out waiting for the GUI socket"
    sleep 0.1
    waited=$((waited + 1))
  done

  local session output
  session="k-$(random_hex16)"
  GUI_PENDING_SESSION="$session"
  printf '%s\n' "$session" > "$RUN_DIR/gui.session"
  output="$(automation "$session" open --socket "$sock" 2>&1)" || gui_start_failed "cannot open the GUI session: $output"
  waited=0
  until [[ "$(automation "$session" windows 2>/dev/null)" == *'[content]'* ]]; do
    is_running_child "$pid" || gui_start_failed "GUI exited early"
    [[ "$waited" -lt 150 ]] || gui_start_failed "timed out waiting for the GUI window"
    sleep 0.1
    waited=$((waited + 1))
  done
  output="$(automation "$session" wait --timeout 15s 2>&1)" || gui_start_failed "GUI window did not settle: $output"
  is_gui_process "$pid" || gui_start_failed "GUI pid $pid does not run $app_bin"
  printf '%s\n' "$pid" > "$RUN_DIR/gui.pid"
  GUI_PENDING="false"
  release_run_lock

  printf 'GUI_READY GUI_APP=%s GUI_PID=%s GUI_SOCK=%s MYGO_AUTOMATION_BIN=%s\n' \
    "$app" "$pid" "$sock" "$RUN_DIR/bin/mygo-automation"
}

take_gui_screenshot() {
  local target="${!#}" output
  output="$("${@:1:$#-1}" "$GUI_PENDING_SHOT")" || return $?
  python3 -E "$SCRIPT_DIR/evidence.py" publish-screenshot \
    "$EVIDENCE_DIR" "$EVIDENCE_DIR_ID" "${target##*/}" "$GUI_PENDING_SHOT" || return 1
  printf '%s %s\n' "$target" "${output##* }"
}

drive_gui_screenshot() {
  local label="$1" session="$2" window="" path="" paths=0
  shift 2
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --window)
        [[ $# -ge 2 ]] || die "--window needs a value"
        window="$2"
        shift 2
        ;;
      --window=*)
        window="${1#*=}"
        shift
        ;;
      -*)
        die "gui-drive screenshot takes only --window <w> and one path, not: $1"
        ;;
      *)
        path="$1"
        paths=$((paths + 1))
        shift
        ;;
    esac
  done
  [[ "$paths" -eq 1 && -n "$path" ]] || die "gui-drive screenshot needs exactly one path"
  local name="${path#"$EVIDENCE_DIR/gui/"}"
  matches_ascii "$name" '^[A-Za-z0-9_][A-Za-z0-9_.-]*\.png$' && [[ "$name" != *..* ]] \
    || die "screenshot path must be <name>.png or $EVIDENCE_DIR/gui/<name>.png: $path"

  local command=("$RUN_DIR/bin/mygo-automation" screenshot --session "$session")
  [[ -z "$window" ]] || command+=(--window "$window")
  mkdir -p -m 0700 "$RUN_DIR/gui-tmp"
  GUI_PENDING_SHOT="$RUN_DIR/gui-tmp/$(random_hex16).png"
  (
    export_gui_env
    run_with_transcript "$label" /dev/null take_gui_screenshot "${command[@]}" "$EVIDENCE_DIR/gui/$name"
  )
}

cmd_gui_drive() {
  require_cmd python3

  local run_dir=""
  local label=""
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
      --)
        shift
        break
        ;;
      *)
        die "unknown gui-drive flag before --: $1"
        ;;
    esac
  done

  load_env "$run_dir"
  require_evidence_label "$label"
  [[ $# -gt 0 ]] || die "missing mygo-automation command after --"
  case "$1" in
    open|close) die "gui-start and gui-stop own the automation session, refusing to drive: $1" ;;
  esac
  local arg
  for arg in "$@"; do
    ! matches_ascii "$arg" '^-+session(=|$)' || die "gui-drive sets --session itself, remove it from the command"
  done

  require_pinned_evidence
  acquire_gui_lock
  require_running_gui
  local session
  session="$(gui_record gui.session)"
  if [[ "$1" == "screenshot" ]]; then
    drive_gui_screenshot "$label" "$session" "${@:2}"
    return 0
  fi
  (
    export_gui_env
    run_with_transcript "$label" /dev/null "$RUN_DIR/bin/mygo-automation" "$1" --session "$session" "${@:2}"
  )
}

cmd_gui_stop() {
  local run_dir=""
  while [[ $# -gt 0 ]]; do
    case "$1" in
      --run-dir)
        run_dir="${2:-}"
        shift 2
        ;;
      *)
        die "unknown gui-stop flag: $1"
        ;;
    esac
  done

  load_env "$run_dir"
  lock_loaded_run

  if ! has_gui_state; then
    printf 'GUI_STOPPED (not running)\n'
    return 0
  fi
  stop_recorded_gui || die "cannot stop the GUI of this run: $RUN_DIR"
  printf 'GUI_STOPPED\n'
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

  local gui_state="not-started"
  if [[ -f "$RUN_DIR/gui.pid" ]]; then
    acquire_gui_lock
    require_running_gui
    require_gui_answers
    gui_state="up ($(gui_record gui.app), pid=$(gui_record gui.pid), sock=$(gui_record gui.sock), session=$(gui_record gui.session))"
    release_gui_lock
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
  printf 'GUI=%s\n' "$gui_state"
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
  require_evidence_label "$label"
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
  LOCALAPPDATA="$LOCALAPPDATA" run_with_transcript "$label" "$stdin_file" "$KURAMAI_BIN" "$@"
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

  load_env "$run_dir"
  lock_loaded_run
  if has_gui_state; then
    cmd_gui_stop --run-dir "$run_dir"
  fi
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
  [[ -n "$sub" ]] || die "usage: $0 <launch|doctor|drive|r2-start|r2-stop|gui-start|gui-drive|gui-stop|screens|cleanup> [args...]"
  shift
  trap on_exit EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM
  case "$sub" in
    launch) cmd_launch "$@" ;;
    doctor) cmd_doctor "$@" ;;
    drive) cmd_drive "$@" ;;
    r2-start) cmd_r2_start "$@" ;;
    r2-stop) cmd_r2_stop "$@" ;;
    gui-start) cmd_gui_start "$@" ;;
    gui-drive) cmd_gui_drive "$@" ;;
    gui-stop) cmd_gui_stop "$@" ;;
    screens) cmd_screens "$@" ;;
    cleanup) cmd_cleanup "$@" ;;
    *) die "unknown subcommand: $sub" ;;
  esac
}

main "$@"
