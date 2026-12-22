#!/bin/sh
set -eu
cd "$(dirname "$0")"
exec /usr/bin/env -i HOME="$HOME" PATH="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin" LANG=ru_RU.UTF-8 python3.13 -IB tools/lab_terminal/protection_join/monitor.py "$@"
