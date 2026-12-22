#!/bin/sh
# Opt-in, offline cross-compilation of the public CLI. Does not run artifacts.
set -eu

requested_go=${GO:-go}
go_bin=$(command -v "$requested_go") || {
    printf 'FAIL: could not locate Go: %s\n' "$requested_go" >&2
    exit 1
}
case "$go_bin" in
    /*) ;;
    */*) go_bin="$(pwd -P)/$go_bin" ;;
    *) printf 'FAIL: Go did not resolve to an executable path: %s\n' "$go_bin" >&2; exit 1 ;;
esac

repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
scratch=$(mktemp -d /tmp/atomloom-cross-build.XXXXXXXX)
trap 'rm -rf "$scratch"' 0
trap 'exit 1' HUP INT TERM

export GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local
export GOFLAGS=-mod=readonly CGO_ENABLED=0
# Ignore inherited private-module exceptions to the offline proxy.
export GOPRIVATE= GONOPROXY=none GONOSUMDB=none
cd "$repo"

for target in darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64; do
    os=${target%/*}
    arch=${target#*/}
    artifact="$scratch/atomloom-$os-$arch"
    if [ "$os" = windows ]; then artifact="$artifact.exe"; fi
    printf '==> Cross-build %s (CGO_ENABLED=0)\n' "$target"
    if GOOS="$os" GOARCH="$arch" "$go_bin" build -trimpath -o "$artifact" ./cmd/atomloom; then
        if [ ! -s "$artifact" ]; then
            printf 'FAIL: cross-build for %s produced no artifact\n' "$target" >&2
            exit 1
        fi
    else
        status=$?
        printf 'FAIL: cross-build for %s (Go exit %s)\n' "$target" "$status" >&2
        exit "$status"
    fi
done
printf '%s\n' 'AtomLoom CLI cross-build passed for darwin/amd64, linux/amd64, linux/arm64, windows/amd64, windows/arm64. Native execution was not tested.'
