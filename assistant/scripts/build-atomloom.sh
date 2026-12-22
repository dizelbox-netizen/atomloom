#!/bin/bash
# Build only. Never start or restart any service here.
set -euo pipefail
umask 077
APP="$(cd "$(dirname "$0")/.." && pwd -P)"
LIB="$(cd "${ATOMLOOM_LIB:-$HOME/go/src/github.com/dizelbox-netizen/atomloom}" && pwd -P)"
DEV="${ATOMLOOM_DEV:-$HOME/.local/state/atomloom-dev}"
fingerprint() {
  shasum -a 256 "$APP"/loomhost/*.go "$LIB"/*.go "$LIB"/std/*.go "$LIB"/webdata/*.go "$LIB"/textdsl/*.go "$LIB"/event/*.go "$LIB"/provenance/*.go \
    "$LIB"/go.mod "$LIB"/go.sum "$LIB"/loom.schema.json | shasum -a 256 | cut -d' ' -f1
}
stamp="$DEV/bin/atomloom-host.sources"
revision="$(fingerprint)"
if [[ "${1:-}" == --check ]]; then
  [[ -x "$DEV/bin/atomloom-host" && -f "$stamp" && "$(cat "$stamp")" == "$revision" ]]
  exit
fi
if [[ "${1:-}" == --if-changed && -x "$DEV/bin/atomloom-host" && -f "$stamp" && "$(cat "$stamp")" == "$revision" ]]; then
  exit 0
fi
mkdir -p "$DEV/bridge" "$DEV/bin"
cd "$DEV/bridge"
export GOFLAGS=-mod=readonly GOTOOLCHAIN=local GOPROXY=off
unset GOWORK
[[ -f go.mod ]] || go mod init local.invalid/assistant-bridge
[[ -f go.work ]] || go work init . "$LIB"
export GOWORK="$PWD/go.work"
[[ "$(go list -m -f '{{.Dir}}' github.com/dizelbox-netizen/atomloom)" == "$LIB" ]]
tmp="$(mktemp -d "$DEV/bin/build.XXXXXXXX")"
trap 'rm -f "$tmp/atomloom-host" "$tmp/sources"; rmdir "$tmp"' EXIT
# The library can change while the assistant is running its release checks.
# Keep the previous host live and recheck all sources in the same build cache.
for attempt in 1 2 3; do
  (cd "$APP/loomhost" && go test -race -count=1 "$APP"/loomhost/*.go)
  sources=()
  for file in "$APP"/loomhost/*.go; do
    [[ "$file" == *_test.go ]] || sources+=("$file")
  done
  go vet "${sources[@]}"
  go build -trimpath -o "$tmp/atomloom-host" "${sources[@]}"
  latest="$(fingerprint)"
  if [[ "$revision" == "$latest" ]]; then break; fi
  if [[ "$attempt" == 3 ]]; then
    echo "AtomLoom changed during build. Retry." >&2
    exit 1
  fi
  echo "AtomLoom sources changed. Rechecking before installation." >&2
  rm -f "$tmp/atomloom-host"
  revision="$latest"
done
printf '%s\n' "$revision" > "$tmp/sources"
mv "$tmp/atomloom-host" "$DEV/bin/atomloom-host"
mv "$tmp/sources" "$stamp"
printf 'Built %s using %s\n' "$DEV/bin/atomloom-host" "$GOWORK"
