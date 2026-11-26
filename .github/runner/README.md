# Self-hosted runner

Read this only when maintaining the runners. `ci.yml` and `pr-body.yml` run on `runs-on: [self-hosted, kuramai-wsl]`; `ios.yml` stays on `macos-latest`. Moving CI back to GitHub-hosted runners means restoring the `setup-*` actions and caches from git history (before #288), not only changing `runs-on`.

## Where

- The WSL distro `Ubuntu-Runner` on the user's Windows PC holds 2 runners: `wsl-runner-1` in `~/actions-runner` and `wsl-runner-2` in `~/actions-runner-2`, systemd services `actions.runner.JayWu07291-kuramai.wsl-runner-*`, running as user `gh-runner`. A PR starts 2 jobs at once (`check` and `closes-issue`), one per runner.
- The Windows scheduled task `PC24x7-WSLRunnerKeepAlive` starts the distro at boot and keeps it running: without an attached `wsl.exe` process, WSL stops the distro and the runners with it.

## Offline

When the PC is off or the distro is stopped, jobs queue and never fall back to GitHub.

- Check: `gh api repos/JayWu07291/kuramai/actions/runners --jq '.runners[]|"\(.name) \(.status)"'`.
- Start: `Start-ScheduledTask PC24x7-WSLRunnerKeepAlive`.
- Changing the distro or the task is outside the repo: ask the user first.

## Setup files

This folder holds what runs in the distro. `install.sh` (as root) installs the packages, the cleanup script and its timer, caps journald, and writes each runner's `.env`. The distro has automount off, so pipe the folder in:

```sh
tar -C .github/runner -cf - . | wsl.exe -d Ubuntu-Runner -u root -- bash -c 'rm -rf /root/runner-setup && mkdir /root/runner-setup && tar -xf - -C /root/runner-setup && bash /root/runner-setup/install.sh'
```

Run it again after editing any file here, and to upgrade Node within 24.x.

- **Versions** still come from the repo: pnpm switches itself to `packageManager` in `package.json`; `GOTOOLCHAIN=auto` in each `.env` makes the system Go download the toolchain `go.mod` names, and the CI step puts that toolchain's `bin` first on `PATH`, because `scripts/check.ts` calls `gofmt` directly. Node is whatever 24.x `install.sh` last installed.
- **One home per runner**: each `.env` sets its own `HOME` and `TMPDIR`. With a shared `/tmp`, 2 CI runs at once fail with `parallel golangci-lint is running`.
- **Cleanup**: `systemd-tmpfiles-clean.timer` deletes files older than 1 day in each runner's `tmp` (Vitest leaves `miniflare-assets-*`). Every Sunday 04:00 `gh-runner-cleanup.timer` runs `cleanup.sh`: it waits for both runners to be idle, stops them, deletes `_work/_tool`, each `home` and `tmp`, and old `_diag` logs, then starts them. The first CI after it downloads the toolchains and packages again and runs slower.
- **Labels**: `.github/actionlint.yaml` lists `kuramai-wsl`; add any new runner label there too.
- **Step count**: the runner uploads each step's log one by one, so every step, including an action's post step, adds time. Keep CI 1 job with few steps.
