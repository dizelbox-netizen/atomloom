#!/bin/bash
set -euo pipefail
dir=$(cd "$(dirname "$0")" && pwd)
w=$(cd "$1" && pwd)
root=$PWD
mkdir -p "$w/source/measure"
cp "$dir/extend.go.txt" "$w/source/measure/extend.go"
cd "$w/source"
GOPROXY=off GOMAXPROCS=2 GOFLAGS='-p=1 -mod=readonly' nice -n 15 go build -trimpath -buildvcs=false -o "$w/bin/extend" ./measure/extend.go
env -i PATH=/usr/bin:/bin GOMAXPROCS=2 /usr/bin/sandbox-exec -p '(version 1)(allow default)(deny network*)' "$w/bin/extend" "$w" "$root"
