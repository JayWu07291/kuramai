#!/usr/bin/env bash
set -euo pipefail

src=$(cd "$(dirname "$0")" && pwd)
base=/home/gh-runner

install -m 755 "$src/cleanup.sh" /usr/local/sbin/gh-runner-cleanup
install -m 755 "$src/job-completed.sh" /usr/local/sbin/gh-runner-job-completed.sh
install -m 644 "$src/gh-runner-cleanup.service" "$src/gh-runner-cleanup.timer" /etc/systemd/system/

install -d /etc/systemd/journald.conf.d
printf '[Journal]\nSystemMaxUse=200M\n' > /etc/systemd/journald.conf.d/size.conf
systemctl restart systemd-journald

for dir in "$base"/actions-runner "$base"/actions-runner-2; do
  install -d -o gh-runner -g gh-runner "$dir/home" "$dir/tmp"
  sed -i '/^HOME=/d;/^TMPDIR=/d;/^ACTIONS_RUNNER_HOOK_JOB_COMPLETED=/d' "$dir/.env"
  printf 'HOME=%s\nTMPDIR=%s\nACTIONS_RUNNER_HOOK_JOB_COMPLETED=%s\n' \
    "$dir/home" "$dir/tmp" /usr/local/sbin/gh-runner-job-completed.sh >> "$dir/.env"
  chown gh-runner:gh-runner "$dir/.env"
done

systemctl daemon-reload
systemctl enable --now gh-runner-cleanup.timer
systemctl restart 'actions.runner.JayWu07291-kuramai.wsl-runner-*'
