#!/bin/sh
# Exercise an independent Go formula host through an installed Python client.
set -eu

if [ "$#" -ne 2 ] && [ "$#" -ne 3 ]; then
    printf '%s\n' 'usage: run.sh INSTALLED_PYTHON STOCK_ATOMLOOM [INSTALLED_SDK_TEST_DIR]' >&2
    exit 2
fi
absolute_executable() {
    dir=$(CDPATH= cd -- "$(dirname -- "$1")" && pwd -P) || return 1
    path=$dir/$(basename -- "$1")
    if [ ! -x "$path" ] || [ ! -f "$path" ]; then
        printf '%s\n' "not an executable: $1" >&2
        return 1
    fi
    printf '%s\n' "$path"
}
python=$(absolute_executable "$1")
stock=$(absolute_executable "$2")
if [ "$#" -eq 3 ]; then
    tests=$(CDPATH= cd -- "$3" && pwd -P)
fi
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd -P)
repo=$(CDPATH= cd -- "$here/../.." && pwd -P)
go_bin=$(command -v "${GO:-go}")
case "$go_bin" in /*) ;; *) go_bin=$(absolute_executable "$go_bin");; esac
scratch=$(mktemp -d /tmp/atomloom-custom-protocol.XXXXXXXX)
trap 'rm -rf "$scratch"' 0
trap 'exit 1' HUP INT TERM

export GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOFLAGS=
export GOPRIVATE= GONOPROXY=none GONOSUMDB=none
mkdir "$scratch/module" "$scratch/module/custom" "$scratch/consumer"
cp "$here/go.mod" "$here/main.go" "$scratch/module/"
cp "$here/custom/atoms.go" "$scratch/module/custom/"
cp "$here/verify.py" "$scratch/consumer/"
(
    cd "$scratch/module"
    "$go_bin" mod edit "-replace=github.com/dizelbox-netizen/atomloom=$repo"
    "$go_bin" build -mod=mod -o "$scratch/custom-engine" .
)
(
    cd "$scratch/consumer"
    "$python" -I verify.py "$scratch/custom-engine" "$stock"
)
if [ "$#" -eq 3 ]; then
    ATOMLOOM_TEST_BINARY="$stock" ATOMLOOM_TEST_CUSTOM_BINARY="$scratch/custom-engine" \
        "$python" -I -B -m unittest discover -s "$tests" -v
fi
