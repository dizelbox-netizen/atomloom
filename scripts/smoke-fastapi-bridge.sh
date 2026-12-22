#!/bin/sh
# Optional consumer smoke. Use a trusted local wheelhouse and native CLI.
set -eu
if [ "$#" -lt 1 ] || [ "$#" -gt 2 ]; then
    printf 'Usage: sh %s LOCAL_WHEELHOUSE [TRUSTED_LOCAL_CLI]\n' "${0##*/}" >&2
    exit 2
fi
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
wheelhouse=$(CDPATH= cd -- "$1" && pwd -P)
py=$(command -v "${PYTHON:-python3}")
case "$py" in /*) ;; *) py="$(pwd -P)/$py";; esac
scratch=$(mktemp -d /tmp/atomloom-fastapi-smoke.XXXXXXXX)
trap 'rm -rf "$scratch"' 0
trap 'exit 1' HUP INT TERM
unset PYTHONPATH PYTHONHOME
export PIP_CONFIG_FILE=/dev/null PIP_NO_INDEX=1 PIP_DISABLE_PIP_VERSION_CHECK=1 PIP_NO_CACHE_DIR=1
export GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOAUTH=off
export GOFLAGS=-mod=readonly GOPRIVATE= GONOPROXY=none GONOSUMDB=none

if [ "$#" -eq 2 ]; then
    cli=$("$py" -I -c 'from pathlib import Path; import sys; p=Path(sys.argv[1]).resolve(strict=True); assert p.is_file(); print(p)' "$2")
else
    go=$(command -v "${GO:-go}")
    case "$go" in /*) ;; *) go="$(pwd -P)/$go";; esac
    cli="$scratch/atomloom"
    (cd "$root"; "$go" build -trimpath -buildvcs=false -o "$cli" ./cmd/atomloom)
fi

mkdir "$scratch/src" "$scratch/sdk" "$scratch/local-wheels" "$scratch/consumer"
cp "$root/python/pyproject.toml" "$root/python/README.md" "$scratch/src/"
cp "$root/examples/fastapi-pure-bridge/bridge.py" "$root/examples/fastapi-pure-bridge/check.py" "$scratch/consumer/"
"$py" -I - "$root/python/atomloom" "$scratch/src/atomloom" "$wheelhouse" "$scratch/local-wheels" <<'PY'
from email.parser import BytesParser
from pathlib import Path
import shutil
import sys
import zipfile

sdk, staged, source, wheels = map(Path, sys.argv[1:])
for p in sdk.rglob("*"):
    if p.is_symlink():
        raise SystemExit("SDK staging refuses symlinks")
shutil.copytree(sdk, staged, ignore=shutil.ignore_patterns("__pycache__", "*.pyc", ".DS_Store"))
found = False
for p in sorted(source.glob("*.whl")):
    if p.is_symlink() or not p.is_file():
        raise SystemExit("wheelhouse requires regular .whl files")
    dest = wheels / p.name
    shutil.copyfile(p, dest)
    with zipfile.ZipFile(dest) as wheel:
        names = [entry for entry in wheel.infolist() if entry.filename.endswith(".dist-info/METADATA")]
        if len(names) != 1 or names[0].file_size > 1 << 20:
            raise SystemExit("invalid wheel metadata")
        metadata = BytesParser().parsebytes(wheel.read(names[0]))
        if any("@" in req for req in metadata.get_all("Requires-Dist", [])):
            raise SystemExit("wheel with direct URL requirements refused")
        found |= metadata.get("Name", "").lower() == "fastapi" and metadata.get("Version") == "0.166.0"
if not found:
    raise SystemExit("trusted wheelhouse must contain FastAPI 0.166.0")
PY
"$py" -I -m pip --isolated wheel --no-index --no-deps --no-build-isolation \
    --wheel-dir "$scratch/sdk" "$scratch/src"
"$py" -I -m venv "$scratch/venv"
venv="$scratch/venv/bin/python"
"$venv" -I -m pip --isolated install --no-index --only-binary=:all: \
    --find-links "$scratch/local-wheels" 'fastapi==0.166.0' "$scratch"/sdk/atomloom-*.whl
"$venv" -I -m pip --isolated check
(cd "$scratch/consumer"; "$venv" -E -s check.py "$cli")
