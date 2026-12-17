#!/bin/sh
set -eu
cd "$(dirname "$0")"
exec /usr/bin/env -i HOME="$HOME" PATH="/opt/homebrew/bin:/usr/bin:/bin" TMPDIR="${TMPDIR:-/tmp}" LANG="ru_RU.UTF-8" /opt/homebrew/opt/python@3.14/bin/python3.14 -I -B research/early-sandbox-2026-11-18/open_dashboard.py "$@"
