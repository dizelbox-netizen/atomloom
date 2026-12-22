#!/bin/sh
# Accept an already-built native CLI; the consumer builds in a separate module.
set -eu
if [ "$#" -ne 1 ]; then
  echo "usage: $0 /absolute/path/to/atomloom" >&2
  exit 2
fi
case $1 in /*) cli=$1 ;; *) echo 'CLI path must be absolute' >&2; exit 2 ;; esac
test -x "$cli"
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd -P)
repo=$(CDPATH='' cd -- "$here/../.." && pwd -P)
formula="$repo/examples/event-wait-cli/flow.loom.json"
scratch=$(mktemp -d /tmp/atomloom-pack-export.XXXXXXXX)
trap 'rm -rf -- "$scratch"' EXIT
trap 'exit 1' HUP INT TERM
mkdir "$scratch/consumer" "$scratch/artifacts"
cd "$scratch/consumer"
export GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOFLAGS=
go_bin=${GO:-go}
"$go_bin" mod init example.org/checked-pack-export
"$go_bin" mod edit -require=github.com/dizelbox-netizen/atomloom@v0.0.0 \
    "-replace=github.com/dizelbox-netizen/atomloom=$repo"
cp "$here/consumer.go.txt" main.go
"$go_bin" build -mod=mod -o "$scratch/consume" .

printf '%s\n' '{"item":"  sample inventory item  ","quantity":9223372036854775807}' > "$scratch/input.json"
"$cli" validate "$formula" --input "$scratch/input.json" > "$scratch/validation.json"
plan=$("$scratch/consume" validate "$scratch/validation.json")
"$cli" run "$formula" --input "$scratch/input.json" > "$scratch/normal.json"
cd "$scratch/artifacts"
wrap() {
  "$cli" pack-wrap "$formula" --id local.review@1.0.0 --operation "$1" --expect-plan "$2" --out "$3"
}
op=local.review.check@1.0.0
wrap "$op" "$plan" first.json > "$scratch/wrap-first.json"
wrap "$op" "$plan" second.json > "$scratch/wrap-second.json"
cmp first.json second.json
wrong=0000000000000000000000000000000000000000000000000000000000000000
case "$plan" in "$wrong") wrong=1111111111111111111111111111111111111111111111111111111111111111 ;; esac
reject() {
  code=$1
  shift
  if wrap "$@" > "$scratch/rejected.out" 2> "$scratch/rejected.err"; then
    echo 'unexpectedly accepted invalid export' >&2
    exit 1
  fi
  test ! -s "$scratch/rejected.out"
  "$scratch/consume" error "$scratch/rejected.err" "$code"
}
reject conflict "$op" "$wrong" wrong-plan.json
reject conflict "$op" "$wrong" ../outside.json
reject invalid_input local.unrelated.check@1.0.0 "$plan" wrong-namespace.json
cp first.json "$scratch/before.json"
reject conflict "$op" "$plan" first.json
cmp first.json "$scratch/before.json"
# No partial regular entries, temporary files or symlinks remain here.
test "$(find . ! -name . | LC_ALL=C sort)" = "$(printf '%s\n' ./first.json ./second.json)"
test ! -e "$scratch/outside.json"

"$scratch/consume" consume first.json second.json "$plan" "$scratch/input.json" "$scratch/normal.json" \
    "$scratch/wrap-first.json" "$scratch/wrap-second.json"
