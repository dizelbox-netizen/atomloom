#!/bin/bash
set -euo pipefail
w=$(cd "$1" && pwd)
dir=$(cd "$(dirname "$0")" && pwd)
project=$PWD
shift
python3 -B "$dir/prepare.py" "$w" "$@"
cd "$w/source"
export GOPROXY=off GOMAXPROCS=2 GOFLAGS='-p=1 -mod=readonly'
nice -n 15 go test -c -vet=off -overlay="$w/overlay.json" -o "$w/bin/trial.test" .
ids=$(IFS=,;echo "$*")
policy="(version 1)(allow default)(deny network*)(deny file-write* (subpath \"$project\"))"
env -i PATH=/usr/bin:/bin GOMAXPROCS=2 TT_WORK="$w" TT_NUMBERS="$ids" TT_AGAIN="${TT_AGAIN:-no}" TT_RAW="$project/ai_strategy_data/raw" nice -n 15 /usr/bin/sandbox-exec -p "$policy" "$w/bin/trial.test" -test.run '^TestPrivateRecalculation$' -test.timeout=90m -test.v
