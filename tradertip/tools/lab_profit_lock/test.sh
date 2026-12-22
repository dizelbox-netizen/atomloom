#!/bin/bash
set -euo pipefail
work=$(cd "$1" && pwd)
project=$PWD
exec python3 -IB "$(dirname "$0")/../clean_build.py" -- /bin/bash -euo pipefail -s -- "$work" "$project" <<'BUILD'
work=$1
project=$2
cd "$work/source"
export GOPROXY=off GOMAXPROCS=2 GOFLAGS='-p=1 -mod=readonly'
nice -n 15 go test -race -count=1 ./internal/proactive/profitlock
nice -n 15 go test -race -c -vet=off -o "$TT_BUILD_DIR/profit.test" .
env -i PATH=/usr/bin:/bin GOMAXPROCS=2 TMPDIR="$TMPDIR" /usr/bin/sandbox-exec -p "(version 1)(allow default)(deny network*)(deny file-write* (subpath \"$project\"))" "$TT_BUILD_DIR/profit.test" -test.run '^Test(LabProfitLock|LabAgeExit|LabFormulaTrailing|LabFormulaExitTrails|LabHistoryAbsences|LabWarmup|LabMinuteQueueResult|LabHistoryScope)' -test.v -test.count=1
BUILD
