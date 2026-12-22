#!/bin/sh
# Independent offline acceptance for exact dependency-pinned local export.
set -eu
if [ "$#" -ne 1 ]; then
  echo "usage: $0 /absolute/path/to/atomloom" >&2
  exit 2
fi
case $1 in /*) cli=$1 ;; *) echo 'CLI path must be absolute' >&2; exit 2 ;; esac
test -x "$cli"
here=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd -P)
fixture="$here/../pinned-map"
scratch=$(mktemp -d /tmp/atomloom-dependent-export.XXXXXXXX)
trap 'rm -rf -- "$scratch"' EXIT
trap 'exit 1' HUP INT TERM
mkdir "$scratch/artifacts"
cd "$scratch/artifacts"
lookup="$fixture/lookup.pack.json"
mapper="$fixture/mapper.pack.json"
formula="$fixture/flow.loom.json"
lookup_pin=63bb081c796227b39fcda254a9918b53a86e1eeb3866224970a30c5eb817af7e
mapper_pin=9d88e9c3162549f85ecc313186bf43fb470e5d6ab8f1a621bb44defd232f77fd
id=local.review@1.0.0
op=local.review.map@1.0.0

digest() {
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    sha256sum "$1" | awk '{print $1}'
  fi
}
hash_field() {
  sed -n "s/.*\"$1\":\"\([0-9a-f]*\)\".*/\1/p" "$2"
}
printf '%s\n' '{"rows":[{"id":"zulu","amount":9223372036854775807},{"id":"alpha","amount":-9223372036854775808}]}' > "$scratch/input.json"
printf '%s\n' '{"checked":[{"id":"zulu","value":{"amount":9223372036854775807}},{"id":"alpha","value":{"amount":-9223372036854775808}}]}' > "$scratch/expected.json"
input="$scratch/input.json"
test "$(digest "$lookup")" = "$lookup_pin"
test "$(digest "$mapper")" = "$mapper_pin"
"$cli" validate "$formula" --pack "$lookup" "$lookup_pin" --pack "$mapper" "$mapper_pin" --input "$input" > "$scratch/validate.json"
plan=$(hash_field hash "$scratch/validate.json")
test "${#plan}" = 64
"$cli" run "$formula" --pack "$lookup" "$lookup_pin" --pack "$mapper" "$mapper_pin" --input "$input" > "$scratch/baseline.json"
cmp "$scratch/expected.json" "$scratch/baseline.json"

wrap() {
  out=$1
  shift
  "$cli" pack-wrap "$formula" --id "$id" --operation "$op" --expect-plan "$plan" --out "$out" "$@"
}
wrap first.json --pack "$mapper" "$mapper_pin" --pack "$lookup" "$lookup_pin" > "$scratch/first.out"
wrap second.json --pack "$lookup" "$lookup_pin" --pack "$mapper" "$mapper_pin" > "$scratch/second.out"
cmp first.json second.json
cmp "$scratch/first.out" "$scratch/second.out"
pack_pin=$(digest first.json)
test "$pack_pin" = "$(hash_field sha256 "$scratch/first.out")"
test "$plan" = "$(hash_field plan_sha256 "$scratch/first.out")"
"$cli" hub-run "$op" --resolve-order --pack first.json "$pack_pin" --pack "$mapper" "$mapper_pin" --pack "$lookup" "$lookup_pin" --input "$input" > "$scratch/actual.json"
cmp "$scratch/baseline.json" "$scratch/actual.json"

reject() {
  if wrap "$@" > "$scratch/rejected.out" 2> "$scratch/rejected.err"; then
    echo 'unexpectedly accepted invalid dependent export' >&2
    exit 1
  fi
  test ! -s "$scratch/rejected.out"
  test -s "$scratch/rejected.err"
}
{ cat "$lookup"; printf '\n'; } > "$scratch/whitespace.json"
reject wrong-bytes.json --pack "$mapper" "$mapper_pin" --pack "$scratch/whitespace.json" "$lookup_pin"
sed 's/"value":"amount"/"value":"alternate"/' "$lookup" > "$scratch/changed-child.json"
change_pin=$(digest "$scratch/changed-child.json")
test "$change_pin" != "$lookup_pin"
"$cli" validate "$formula" --pack "$scratch/changed-child.json" "$change_pin" --pack "$mapper" "$mapper_pin" --input "$input" > "$scratch/changed-validate.json"
changed_plan=$(hash_field hash "$scratch/changed-validate.json")
test "${#changed_plan}" = 64
test "$changed_plan" != "$plan"
reject changed-child.json --pack "$mapper" "$mapper_pin" --pack "$scratch/changed-child.json" "$change_pin"
reject missing-dependency.json --pack "$mapper" "$mapper_pin"
# The already prepared mapper contributes the exact key this output tries
# to declare, and the source itself refers to it. No overwrite or recursive
# dispatch is authorized by the new namespace.
if "$cli" pack-wrap "$formula" --id local.mapper@2.0.0 --operation local.mapper.item@1.0.0 --expect-plan "$plan" --out self.json \
  --pack "$mapper" "$mapper_pin" --pack "$lookup" "$lookup_pin" > "$scratch/rejected.out" 2> "$scratch/rejected.err"; then
  echo 'unexpectedly accepted a colliding output operation' >&2
  exit 1
fi
test ! -s "$scratch/rejected.out"
test -s "$scratch/rejected.err"
test "$(find . ! -name . | LC_ALL=C sort)" = "$(printf '%s\n' ./first.json ./second.json)"
printf 'Pinned dependent export passed: plan=%s pack=%s (exact MaxInt64 and MinInt64)\n' "$plan" "$pack_pin"
