#!/bin/sh
set -eu
cd "$(dirname "$0")"
exec /usr/bin/env -i HOME="$HOME" PATH="/usr/bin:/bin" LANG="ru_RU.UTF-8" /usr/bin/python3 -I -B tools/lab_terminal/open_sandbox.py "$@"
