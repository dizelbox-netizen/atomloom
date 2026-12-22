#!/bin/sh
set -eu

example=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
repo=$(CDPATH= cd -- "$example/../.." && pwd)
go=${GO:-/opt/homebrew/bin/go}
python=${PYTHON:-/opt/homebrew/bin/python3.11}
scratch=$(mktemp -d "${TMPDIR:-/tmp}/atomloom-capacity-app.XXXXXX")
trap 'rm -rf "$scratch"' EXIT
trap 'exit 1' HUP INT TERM

case $# in
  0)
    (
      cd "$repo"
      GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local \
        "$go" build -o "$scratch/atomloom" ./cmd/atomloom
    )
    bin="$scratch/atomloom"
    ;;
  1) bin=$1 ;;
  *) echo "usage: $0 [built-cli]" >&2; exit 2 ;;
esac
"$bin" app-lock "$example/app.json" > "$scratch/generated.lock.json"
cmp "$example/app.lock.json" "$scratch/generated.lock.json"
"$bin" verify-app-lock "$example/app.json" --lock "$example/app.lock.json" > "$scratch/verified.json"
"$bin" replay-app "$example/app.json" "$example/replay.json" --lock "$example/app.lock.json" > "$scratch/replay.json"

cp "$example/app.json" "$scratch/changed.json"
printf '\n' >> "$scratch/changed.json"
if "$bin" replay-app "$scratch/changed.json" "$example/replay.json" --lock "$example/app.lock.json" \
    > "$scratch/changed-out.json" 2> "$scratch/changed-error.json"; then
  echo "Changed manifest unexpectedly passed the locked replay" >&2
  exit 1
fi
test ! -s "$scratch/changed-out.json"

"$python" -I - "$scratch" "$example" <<'PY'
import hashlib
import json
import pathlib
import sys

root, example = map(pathlib.Path, sys.argv[1:])
def read(name):
    return json.loads((root / name).read_bytes())

assert read("verified.json") == {"status": "unchanged", "changed": []}
lock = read("generated.lock.json")
assert hashlib.sha256((example / "app.json").read_bytes()).hexdigest() == lock["manifest_sha256"]
report = read("replay.json")
assert report == {"passed": True, "cases": 5, "mismatches": []}, report
assert read("changed-error.json")["code"] == "conflict"
print(json.dumps({"lock": "unchanged", "replay": report, "changed_manifest": "conflict"}))
PY
