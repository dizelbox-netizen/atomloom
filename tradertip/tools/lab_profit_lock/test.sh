#!/bin/bash
set -euo pipefail
work=$(cd "$1" && pwd)
project=$PWD
cd "$work/source"
export GOPROXY=off GOMAXPROCS=2 GOFLAGS='-p=1 -mod=readonly'
nice -n 15 go test -race -count=1 ./internal/proactive/profitlock
nice -n 15 go test -race -c -vet=off -o "$work/bin/profit.test" .
mkdir -p "$work/tests"
env -i PATH=/usr/bin:/bin GOMAXPROCS=2 TMPDIR="$work/tests" /usr/bin/sandbox-exec -p "(version 1)(allow default)(deny network*)(deny file-write* (subpath \"$project\"))" "$work/bin/profit.test" -test.run '^Test(LabProfitLock|LabAgeExit|LabFormulaTrailing|LabFormulaExitTrails|LabHistoryAbsences|LabWarmup|LabMinuteQueueResult|LabHistoryScope)' -test.v -test.count=1
