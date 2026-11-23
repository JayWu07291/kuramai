#!/usr/bin/env bash
set -euo pipefail
find "${TMPDIR:?}" -mindepth 1 -delete
