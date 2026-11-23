#!/usr/bin/env bash
set -euo pipefail

src=$(cd "$(dirname "$0")" && pwd)
base=/home/gh-runner

export DEBIAN_FRONTEND=noninteractive
install -d /etc/apt/keyrings
curl -fsSL https://deb.nodesource.com/gpgkey/nodesource-repo.gpg.key | gpg --dearmor --yes -o /etc/apt/keyrings/nodesource.gpg
echo "deb [signed-by=/etc/apt/keyrings/nodesource.gpg] https://deb.nodesource.com/node_24.x nodistro main" > /etc/apt/sources.list.d/nodesource.list
apt-get update -qq
apt-get install -y -qq git curl jq build-essential unzip zstd nodejs golang-go > /dev/null
npm install -g --silent pnpm@12

install -m 755 "$src/cleanup.sh" /usr/local/sbin/gh-runner-cleanup
install -m 644 "$src/gh-runner-cleanup.service" "$src/gh-runner-cleanup.timer" /etc/systemd/system/
rm -f /usr/local/sbin/gh-runner-job-completed.sh

install -d /etc/systemd/journald.conf.d
printf '[Journal]\nSystemMaxUse=200M\n' > /etc/systemd/journald.conf.d/size.conf
systemctl restart systemd-journald

: > /etc/tmpfiles.d/gh-runner.conf
for dir in "$base"/actions-runner "$base"/actions-runner-2; do
  install -d -o gh-runner -g gh-runner "$dir/home" "$dir/tmp"
  sed -i '/^HOME=/d;/^TMPDIR=/d;/^GOTOOLCHAIN=/d;/^ACTIONS_RUNNER_HOOK_JOB_COMPLETED=/d' "$dir/.env"
  printf 'HOME=%s\nTMPDIR=%s\nGOTOOLCHAIN=auto\n' "$dir/home" "$dir/tmp" >> "$dir/.env"
  chown gh-runner:gh-runner "$dir/.env"
  echo "e $dir/tmp - - - 1d" >> /etc/tmpfiles.d/gh-runner.conf
done

systemctl daemon-reload
systemctl enable --now gh-runner-cleanup.timer
systemctl restart 'actions.runner.JayWu07291-kuramai.wsl-runner-*'
node --version
pnpm --version
go version
