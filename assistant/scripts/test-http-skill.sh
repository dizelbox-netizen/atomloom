#!/bin/bash
# Compile the loopback-only test peer separately from the installed host.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
tmp="$(mktemp -d /tmp/loom-skill.XXXXXXXX)"
trap 'rm -rf -- "$tmp"; test ! -e "$tmp"; printf "Removed %s\n" "$tmp"' EXIT
echo "Testing in $tmp"
export GOFLAGS=-mod=readonly GOENV=off GOTOOLCHAIN=local GOPROXY=off GOTELEMETRY=off
export GOCACHE="$tmp/cache" GOTMPDIR="$tmp" TMPDIR="$tmp"
export GOWORK="${ATOMLOOM_DEV:-$HOME/.local/state/atomloom-dev}/bridge/go.work"
export ASSISTANT_NO_DOTENV=1 ASSISTANT_AUTO_LOGIN=0 ASSISTANT_AGENT_LOOP_SUPERVISE_S=0
export PYTEST_DISABLE_PLUGIN_AUTOLOAD=1 PYTHONDONTWRITEBYTECODE=1
export ATOMLOOM_TEST_PEER="$tmp/peer"
sources=()
for file in "$PWD"/loomhost/*.go; do
  [[ "$file" == *_test.go ]] || sources+=("$file")
done
go test -c -o "$ATOMLOOM_TEST_PEER" "${sources[@]}" "$PWD/loomhost/http_integration_test.go"
.venv/bin/python -B -m pytest -p no:cacheprovider --basetemp="$tmp/tests" -v tests/test_loom_http_skill.py "$@"
