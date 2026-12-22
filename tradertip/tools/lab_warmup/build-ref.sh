#!/bin/bash
set -euo pipefail
dir=$(cd "$(dirname "$0")" && pwd)
w=$(cd "$1" && pwd)
root=$PWD
exec python3 -IB "$dir/../clean_build.py" -- /bin/bash -euo pipefail -s -- "$dir" "$w" "$root" <<'BUILD'
dir=$1
w=$2
root=$3
cd "$w/source"
# The helper imports internal packages, so its source must stay inside this Go module.
measure=$(mktemp -d ./measure.XXXXXXXX)
trap 'rm -f "$measure/extend.go"; rmdir "$measure"' EXIT
cp "$dir/extend.go.txt" "$measure/extend.go"
GOPROXY=off GOMAXPROCS=2 GOFLAGS='-p=1 -mod=readonly' nice -n 15 go build -trimpath -buildvcs=false -o "$TT_BUILD_DIR/extend" "$measure/extend.go"
env -i PATH=/usr/bin:/bin TMPDIR="$TMPDIR" GOMAXPROCS=2 /usr/bin/sandbox-exec -p '(version 1)(allow default)(deny network*)' "$TT_BUILD_DIR/extend" "$w" "$root"
BUILD
