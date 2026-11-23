#!/usr/bin/env bash
find "${TMPDIR:?}" -mindepth 1 -delete 2> /dev/null || true
