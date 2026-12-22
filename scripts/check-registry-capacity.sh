#!/bin/sh
# Opt-in synthetic benchmark, not a stock operation count.
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
go=$(command -v "${GO:-go}")
case "$go" in /*) ;; *) go="$(pwd -P)/$go";; esac
if [ "$#" -gt 1 ]; then
    printf 'Usage: sh %s [repeats: 3–21]\n' "${0##*/}" >&2
    exit 2
fi
cd "$root"
export GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOAUTH=off
export GOFLAGS=-mod=readonly GOPRIVATE= GONOPROXY=none GONOSUMDB=none GOMAXPROCS=1
"$go" run ./scripts/testdata/registry_capacity.go "${1:-5}"
