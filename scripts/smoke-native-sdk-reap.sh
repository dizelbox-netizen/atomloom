#!/bin/sh
# Optional installed SDK / actual stock direct-child POSIX signal proof.
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
py=$(command -v "${PYTHON:-python3}")
go=$(command -v "${GO:-go}")
case "$py" in /*) ;; *) py="$(pwd -P)/$py";; esac
case "$go" in /*) ;; *) go="$(pwd -P)/$go";; esac
if ! "$py" -I -c 'import os; raise SystemExit(os.name != "posix")'; then
    printf 'The direct-child proof requires POSIX signals.\n' >&2
    exit 2
fi
scratch=$(mktemp -d /tmp/atomloom-native-reap.XXXXXXXX)
trap 'rm -rf "$scratch"' 0
trap 'exit 1' HUP INT TERM
unset PYTHONPATH PYTHONHOME
export GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOAUTH=off
export GOFLAGS=-mod=readonly GOPRIVATE= GONOPROXY=none GONOSUMDB=none
export PIP_CONFIG_FILE=/dev/null PIP_NO_INDEX=1 PIP_DISABLE_PIP_VERSION_CHECK=1 PIP_NO_CACHE_DIR=1
(cd "$root"; "$go" build -trimpath -buildvcs=false -o "$scratch/atomloom" ./cmd/atomloom)
mkdir "$scratch/sdk" "$scratch/wheels"
cp "$root/python/pyproject.toml" "$root/python/README.md" "$scratch/sdk/"
"$py" -I - "$root/python/atomloom" "$scratch/sdk/atomloom" <<'PY'
from pathlib import Path
import shutil
import sys

source, stage = map(Path, sys.argv[1:])
if any(p.is_symlink() for p in source.rglob("*")):
    raise SystemExit("unexpected SDK symlink")
shutil.copytree(source, stage, ignore=shutil.ignore_patterns("__pycache__", "*.pyc", "*.pyo", ".DS_Store"))
PY
"$py" -I -m pip --isolated wheel --no-index --no-deps --no-build-isolation --wheel-dir "$scratch/wheels" "$scratch/sdk"
"$py" -I -m venv "$scratch/venv"
"$scratch/venv/bin/python" -I -m pip --isolated install --no-index --no-deps "$scratch"/wheels/atomloom-*.whl
"$scratch/venv/bin/python" -I "$root/scripts/testdata/native_child_reap.py" "$scratch/atomloom"
