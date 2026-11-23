#!/usr/bin/env bash
set -euo pipefail

base=/home/gh-runner
units=(actions.runner.JayWu07291-kuramai.wsl-runner-1 actions.runner.JayWu07291-kuramai.wsl-runner-2)

for _ in $(seq 60); do
  pgrep -u gh-runner -f Runner.Worker > /dev/null || break
  sleep 30
done
if pgrep -u gh-runner -f Runner.Worker > /dev/null; then
  echo "runner 忙了 30 分鐘，這次不清理。"
  exit 0
fi

systemctl stop "${units[@]}"
trap 'systemctl start "${units[@]}"' EXIT

for dir in "$base"/actions-runner "$base"/actions-runner-2; do
  rm -rf "$dir/_work/_tool"
  find "$dir/home" "$dir/tmp" -mindepth 1 -maxdepth 1 -exec rm -rf {} +
  find "$dir/_diag" -type f -mtime +7 -delete
  du -sh "$dir"
done
