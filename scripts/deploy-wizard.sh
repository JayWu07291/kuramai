#!/usr/bin/env bash

set -euo pipefail

if [[ -t 1 ]] && command -v tput >/dev/null 2>&1 && [[ "$(tput colors 2>/dev/null || echo 0)" -ge 8 ]]; then
  BOLD=$(tput bold); DIM=$(tput dim); RESET=$(tput sgr0)
  BLUE=$(tput setaf 4); GREEN=$(tput setaf 2); YELLOW=$(tput setaf 3); RED=$(tput setaf 1)
else
  BOLD=""; DIM=""; RESET=""; BLUE=""; GREEN=""; YELLOW=""; RED=""
fi

TOTAL_STAGES=0

_STAGE_INDEX=0
ENV_FILE="${ENV_FILE:-.env}"
WRITTEN_ENV=()
WRITTEN_SECRET=()
SKIPPED=()

_clear() {
  [[ -t 1 ]] || return 0
  if command -v tput >/dev/null 2>&1; then tput clear; else printf '\033[2J\033[3J\033[H'; fi
}

banner() {
  _clear
  printf '\n%s%s  %s%s\n' "$BOLD" "$BLUE" "$1" "$RESET"
  printf '%s  %s stages%s\n\n' "$DIM" "$TOTAL_STAGES" "$RESET"
  printf '%s  You drive the browser; this wizard tells you exactly what to do and\n' "$DIM"
  printf '  captures the values you copy back. Stop any time with Ctrl-C and re-run\n'
  printf '  later, since it remembers values already saved.%s\n' "$RESET"
  pause "Ready to start?"
}

stage() {
  _clear
  _STAGE_INDEX=$((_STAGE_INDEX + 1))
  printf '\n%s%s▸ Stage %s/%s · %s%s\n' \
    "$BOLD" "$BLUE" "$_STAGE_INDEX" "$TOTAL_STAGES" "$1" "$RESET"
}

say()  { printf '  %s\n' "$1"; }
step() { printf '  %s•%s %s\n' "$BLUE" "$RESET" "$1"; }
note() { printf '  %s%s%s\n' "$DIM" "$1" "$RESET"; }
warn() { printf '  %s⚠ %s%s\n' "$YELLOW" "$1" "$RESET"; }

open_url() {
  local url="$1"
  printf '  %s↗ opening%s %s\n' "$GREEN" "$RESET" "$url"
  { if   command -v wslview     >/dev/null 2>&1; then wslview "$url"
    elif command -v explorer.exe >/dev/null 2>&1; then explorer.exe "$url"
    elif command -v xdg-open    >/dev/null 2>&1; then xdg-open "$url"
    elif command -v open        >/dev/null 2>&1; then open "$url"
    else warn "couldn't open a browser; visit it manually: $url"; fi
  } >/dev/null 2>&1 || warn "couldn't open a browser, so visit it manually: $url"
}

pause() {
  printf '  %s%s%s ' "$DIM" "${1:-Press Enter to continue}" "$RESET"
  read -r _ || true
}

confirm() {
  local reply=""
  printf '  %s? %s [y/N] ' "$YELLOW" "$1"
  read -r reply || true
  [[ "$reply" =~ ^[Yy] ]]
}

_existing() {
  [[ -f "$ENV_FILE" ]] || return 1
  local line; line=$(grep -E "^${1}=" "$ENV_FILE" | tail -n1) || return 1
  printf '%s' "${line#*=}"
}

ask() {
  local key="$1" prompt="$2" current input
  current=$(_existing "$key" || true)
  if [[ -n "$current" ]]; then
    printf '  %s%s%s %s[Enter keeps current]%s ' "$BOLD" "$prompt" "$RESET" "$DIM" "$RESET"
  else
    printf '  %s%s%s ' "$BOLD" "$prompt" "$RESET"
  fi
  read -r input || true
  [[ -z "$input" && -n "$current" ]] && input="$current"
  printf -v "$key" '%s' "$input"
}

ask_secret() {
  local key="$1" prompt="$2" current input
  current=$(_existing "$key" || true)
  if [[ -n "$current" ]]; then
    printf '  %s%s%s %s[Enter keeps current]%s ' "$BOLD" "$prompt" "$RESET" "$DIM" "$RESET"
  else
    printf '  %s%s%s ' "$BOLD" "$prompt" "$RESET"
  fi
  read -rs input || true
  printf '\n'
  [[ -z "$input" && -n "$current" ]] && input="$current"
  printf -v "$key" '%s' "$input"
}

write_env() {
  local key="$1" value="$2" tmp
  touch "$ENV_FILE"
  tmp=$(mktemp)
  grep -vE "^${key}=" "$ENV_FILE" > "$tmp" || true
  printf '%s=%s\n' "$key" "$value" >> "$tmp"
  mv "$tmp" "$ENV_FILE"
  WRITTEN_ENV+=("$key")
  printf '  %s✓ wrote%s %s → %s\n' "$GREEN" "$RESET" "$key" "$ENV_FILE"
}

set_secret() {
  local name="$1" value="$2"
  if command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; then
    if printf '%s' "$value" | gh secret set "$name" >/dev/null 2>&1; then
      WRITTEN_SECRET+=("$name")
      printf '  %s✓ set%s GitHub secret %s\n' "$GREEN" "$RESET" "$name"
      return
    fi
  fi
  SKIPPED+=("GitHub secret $name (set it manually: gh secret set $name)")
  warn "skipped GitHub secret $name: gh not ready; set it later"
}

set_var() {
  local name="$1" value="$2"
  if command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; then
    if gh variable set "$name" --body "$value" >/dev/null 2>&1; then
      printf '  %s✓ set%s GitHub variable %s\n' "$GREEN" "$RESET" "$name"
      return
    fi
  fi
  SKIPPED+=("GitHub variable $name")
  warn "skipped GitHub variable $name, gh not ready; set it later"
}

finish() {
  _clear
  printf '\n%s%s  ✓ Setup complete%s\n' "$BOLD" "$GREEN" "$RESET"
  (( ${#WRITTEN_ENV[@]} ))    && note "wrote ${#WRITTEN_ENV[@]} value(s) to $ENV_FILE: ${WRITTEN_ENV[*]}"
  (( ${#WRITTEN_SECRET[@]} )) && note "set ${#WRITTEN_SECRET[@]} GitHub secret(s): ${WRITTEN_SECRET[*]}"
  if (( ${#SKIPPED[@]} )); then
    printf '\n'; warn "still to do by hand:"
    for s in "${SKIPPED[@]}"; do note "  - $s"; done
  fi
  printf '\n'
}

cd "$(dirname "$0")/.."

ENV_FILE=".deploy.vars"
FAILED=()

wr() { pnpm exec wrangler "$@"; }

if ! command -v pnpm >/dev/null 2>&1; then
  warn "找不到 pnpm，請先安裝 pnpm（版本見 package.json 的 packageManager）再重跑。"
  exit 1
fi

if ! command -v node >/dev/null 2>&1; then
  node_dir=$(dirname "$(command -v npx)")
  if [[ -x "$node_dir/node.exe" ]]; then
    node() { "$node_dir/node.exe" "$@"; }
  elif [[ -x "$node_dir/node" ]]; then
    node() { "$node_dir/node" "$@"; }
  else
    warn "找不到 node，請先把 Node.js 的安裝資料夾加進 PATH 再重跑。"
    exit 1
  fi
fi

json_field() {
  node -e '
    let s = "";
    process.stdin.on("data", (d) => (s += d)).on("end", () => {
      const [field, match] = process.argv.slice(1);
      for (const x of JSON.parse(s)) if (!match || x.name === match) console.log(x[field]);
    });
  ' "$@"
}

TOTAL_STAGES=9

banner "Ledger 部署到 Cloudflare（#17）"

stage "前置檢查"
if [[ ! -d node_modules ]]; then
  say "還沒安裝套件，先執行 pnpm install --frozen-lockfile。"
  pnpm install --frozen-lockfile
fi
say "wrangler $(wr --version)"
branch=$(git branch --show-current)
if [[ "$branch" != "main" ]]; then
  warn "目前在分支 $branch，正式部署應該從最新的 main 執行。"
  confirm "仍然要繼續嗎？" || exit 1
fi
pause "按 Enter 繼續"

stage "Cloudflare 帳號和 wrangler 登入"
if wr whoami --json >/dev/null 2>&1; then
  say "wrangler 已經登入，略過。"
else
  say "建立免費的 Cloudflare 帳號（不用綁信用卡），已經有帳號就直接登入。"
  open_url "https://dash.cloudflare.com/sign-up"
  step "用 email 註冊，收信完成驗證。"
  pause "帳號建立好、也驗證過 email 後按 Enter"
  say "接著 wrangler 會開瀏覽器請你授權，按 Allow。"
  wr login
fi
wr whoami
pause "確認上面是你的帳號後按 Enter"

stage "D1 資料庫和遠端 migration"
db_id() { wr d1 list --json | json_field uuid ledger; }
DB_ID=$(db_id)
if [[ -z "$DB_ID" ]]; then
  say "帳號裡還沒有名為 ledger 的 D1 資料庫。"
  confirm "現在建立（位置選亞太 apac）嗎？" || exit 1
  wr d1 create ledger --location apac --update-config=false
  DB_ID=$(db_id)
fi
[[ -n "$DB_ID" ]] || { warn "找不到 ledger 資料庫的 ID，請檢查上面的錯誤訊息。"; exit 1; }
say "ledger 資料庫：$DB_ID"
DB_ID="$DB_ID" node -e '
  const fs = require("fs");
  const text = fs.readFileSync("wrangler.jsonc", "utf8");
  const entry = /\{[^{}]*"binding":\s*"DB"[^{}]*\}/.exec(text)?.[0];
  if (!entry) { console.error("wrangler.jsonc 裡找不到 binding 是 DB 的 D1 設定"); process.exit(1); }
  const current = /"database_id":\s*"([^"]*)"/.exec(entry)?.[1];
  if (current === process.env.DB_ID) { console.log("  wrangler.jsonc 的 DB binding 已經是這個 database_id，略過。"); process.exit(0); }
  if (current) { console.error(`wrangler.jsonc 的 DB binding 是另一個 database_id（${current}），請先確認要用哪一個。`); process.exit(1); }
  const fixed = entry.replace(/("database_name":\s*"ledger",)(\s*)/, `$1$2"database_id": "${process.env.DB_ID}",$2`);
  if (fixed === entry) { console.error("DB binding 裡找不到 \"database_name\": \"ledger\","); process.exit(1); }
  fs.writeFileSync("wrangler.jsonc", text.replace(entry, fixed));
  console.log("  ✓ wrote database_id → wrangler.jsonc 的 DB binding（記得照 issue 流程 commit）");
'
say "接著把 worker/migrations 套用到遠端資料庫，wrangler 會列出還沒套用的檔案並再問一次。"
wr d1 migrations apply ledger --remote
pause "migration 套用完後按 Enter"

stage "第一次部署"
say "先部署一次，Worker 存在後才能在它的設定裡開啟 Access。"
note "這時還沒設定 ACCESS_* 值，API 一律回 500 ACCESS_NOT_CONFIGURED，不會傳出任何資料。"
note "新帳號第一次部署時，wrangler 會請你取一個 workers.dev 子網域。"
if confirm "現在建置並部署嗎？"; then
  wr deploy
fi
step "從上面的輸出複製網址，格式是 https://ledger.<子網域>.workers.dev"
ask WORKER_URL "貼上 Worker 網址："
WORKER_URL="${WORKER_URL%/}"
[[ "$WORKER_URL" =~ ^https://[^/]+\.workers\.dev$ ]] || { warn "網址格式不對：$WORKER_URL"; exit 1; }
write_env WORKER_URL "$WORKER_URL"
pause "按 Enter 繼續"

stage "Zero Trust 和 Google 登入"
say "先啟用 Zero Trust（免費方案）並取團隊名稱。"
open_url "https://one.dash.cloudflare.com/"
step "選你的帳號，依照引導取一個團隊名稱（team name），方案選 Free。"
note "如果結帳頁要求付款方式，先停下來：issue 的前提是不用綁信用卡。"
step "團隊網域在 Zero Trust → Settings 的 Team name and domain，格式是 <團隊>.cloudflareaccess.com。"
ask ACCESS_TEAM_DOMAIN "貼上團隊網域："
ACCESS_TEAM_DOMAIN="${ACCESS_TEAM_DOMAIN#https://}"
ACCESS_TEAM_DOMAIN="${ACCESS_TEAM_DOMAIN%%/*}"
[[ "$ACCESS_TEAM_DOMAIN" =~ ^[a-z0-9-]+\.cloudflareaccess\.com$ ]] || { warn "團隊網域格式不對：$ACCESS_TEAM_DOMAIN"; exit 1; }
write_env ACCESS_TEAM_DOMAIN "$ACCESS_TEAM_DOMAIN"
pause "按 Enter 去 Google Cloud 建立 OAuth 用戶端"

say "在 Google Cloud 建立讓 Access 用的 OAuth 用戶端。"
open_url "https://console.cloud.google.com/apis/credentials"
step "沒有專案就先建立一個，例如 ledger-access。"
step "第一次會要求設定 OAuth 同意畫面：使用者類型選 External，並把你自己的 Gmail 加進測試使用者。"
step "Create credentials → OAuth client ID → 應用程式類型選 Web application。"
step "已授權的 JavaScript 來源：https://$ACCESS_TEAM_DOMAIN"
step "已授權的重新導向 URI：https://$ACCESS_TEAM_DOMAIN/cdn-cgi/access/callback"
step "建立後先不要關掉視窗，下一步要用 Client ID 和 Client secret。"
pause "OAuth 用戶端建立好後按 Enter"

say "把 Google 加成 Zero Trust 的登入方式。"
open_url "https://one.dash.cloudflare.com/"
step "Settings → Authentication → Login methods → Add new → Google（新版介面在 Integrations → Identity providers）。"
step "貼上 Google 的 Client ID 和 Client secret，按 Save。"
step "回到登入方式清單，在 Google 那一列按 Test，確認能用你的 Google 帳號登入。"
note "Client secret 只貼在 Cloudflare，精靈不會記錄。"
pause "Test 成功後按 Enter"

stage "在 Worker 開啟 Access"
open_url "https://dash.cloudflare.com/?to=/:account/workers-and-pages"
step "選 ledger → Access 分頁 → Protect this Worker behind Access。"
step "保護範圍選全部流量（不是只保護 preview），然後 Apply Access。"
pause "套用後按 Enter，接著調整這個 Access 應用程式"

open_url "https://one.dash.cloudflare.com/"
step "Access → Applications，打開剛建立的 ledger 應用程式，按 Edit / Configure。"
step "確認網域包含 ${WORKER_URL#https://}。"
step "Policies：只留一條 Allow 規則，Include 選 Emails，只填你自己的 Gmail；刪掉其他 Include 規則。"
step "Login methods：只勾 Google，關掉 One-time PIN 等其他方式。"
step "Session duration 選 1 month，儲存。"
step "在應用程式的 Overview 或 Basic information 複製 Application Audience (AUD) Tag。"
ask ACCESS_AUD "貼上 AUD Tag："
[[ "$ACCESS_AUD" =~ ^[0-9a-f]{64}$ ]] || warn "AUD Tag 通常是 64 個十六進位字元，請再確認一次：$ACCESS_AUD"
write_env ACCESS_AUD "$ACCESS_AUD"
ask ACCESS_ALLOWED_EMAILS "允許登入的 email（多個用逗號分隔，要和 Policy 一致）："
[[ "$ACCESS_ALLOWED_EMAILS" == *@* ]] || { warn "email 格式不對：$ACCESS_ALLOWED_EMAILS"; exit 1; }
write_env ACCESS_ALLOWED_EMAILS "$ACCESS_ALLOWED_EMAILS"
pause "按 Enter 繼續"

stage "把 Access 設定寫進 Worker"
say "用 wrangler secret put 設定三個值，設定後 Worker 會立刻改用新設定。"
if confirm "現在寫入 ACCESS_TEAM_DOMAIN、ACCESS_AUD、ACCESS_ALLOWED_EMAILS 嗎？"; then
  for name in ACCESS_TEAM_DOMAIN ACCESS_AUD ACCESS_ALLOWED_EMAILS; do
    printf '%s' "${!name}" | wr secret put "$name"
  done
fi
pause "按 Enter 繼續"

stage "檢查 secret，正式部署"
secrets=$(wr secret list --format json | json_field name)
printf '%s\n' "$secrets" | sed 's/^/  · /'
missing=()
for name in ACCESS_TEAM_DOMAIN ACCESS_AUD ACCESS_ALLOWED_EMAILS; do
  grep -qx "$name" <<< "$secrets" || missing+=("$name")
done
if (( ${#missing[@]} )); then
  warn "缺少：${missing[*]}。缺任何一項 API 都會拒絕所有請求，請重跑精靈補上。"
  exit 1
fi
if grep -qx ACCESS_DEV_BYPASS <<< "$secrets"; then
  warn "正式環境有 ACCESS_DEV_BYPASS，這個值只該放在本機的 .dev.vars。"
  if confirm "現在刪掉它嗎？"; then
    wr secret delete ACCESS_DEV_BYPASS
  else
    exit 1
  fi
fi
say "三項都在，也沒有 ACCESS_DEV_BYPASS。"
if confirm "現在用最新的程式碼正式部署嗎？"; then
  wr deploy
fi
status=$(curl -s -o /dev/null -w '%{http_code}' "$WORKER_URL/api/bootstrap" || true)
case "$status" in
  302|401|403) say "沒登入時 /api/bootstrap 回 $status，Access 有擋住。" ;;
  *) warn "沒登入時 /api/bootstrap 回 $status，Access 可能沒有保護到這個網址，請回第 6 步檢查。"
     FAILED+=("未登入的請求被 Access 擋下（實際回 $status）") ;;
esac
pause "按 Enter 進入驗收"

stage "在 Windows 和 iPhone 上驗收"
check() { confirm "$1" || FAILED+=("$1"); }

step "Windows：用 Edge 打開 $WORKER_URL，用 Google 帳號登入，新增一筆記帳。"
check "登入後可以正常記帳？"
step "開 Edge 的 InPrivate 視窗打開同一個網址，再試一個沒有授權的 Google 帳號。"
check "兩種情況都只看到 Access 的登入或拒絕頁面，看不到任何資料？"
step "Windows：Edge 右上角 … → 應用程式 → 將此網站安裝為應用程式，從開始功能表打開。"
check "Windows 上安裝的 PWA 可以正常打開並登入？"
step "iPhone：用 Edge 打開 $WORKER_URL 並登入，分享選單 → 加入主畫面，從主畫面打開。"
check "主畫面上的 PWA 是全螢幕打開（沒有網址列）？"
step "iPhone 開飛航模式，在 PWA 裡新增一筆記帳，再關掉飛航模式，等它自動送出。"
check "離線時可以記帳，連線後自動送出？"
step "回到 Windows 的 PWA 重新整理。"
check "Windows 看到和手機同一份資料，包括剛才離線記的那筆？"

if git check-ignore -q "$ENV_FILE" && ! git ls-files --error-unmatch "$ENV_FILE" >/dev/null 2>&1; then
  say "$ENV_FILE 已被 .gitignore 忽略，沒有進 repo。"
else
  FAILED+=("$ENV_FILE 沒有被 .gitignore 忽略，設定值可能會進 repo")
fi

finish
if ! git diff --quiet -- wrangler.jsonc; then
  note "wrangler.jsonc 加了 database_id：照 CLAUDE.md 的 issue 流程開分支、commit、開 PR。"
fi
if (( ${#FAILED[@]} )); then
  warn "驗收沒通過："
  for f in "${FAILED[@]}"; do note "  - $f"; done
  exit 1
fi
say "驗收全部通過，可以勾掉 #17 的驗收條件。"
