#!/bin/sh
# Standalone installed-wheel acceptance for a synthetic review-only handoff.
set -eu
repo=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd -P)
python=${PYTHON:-python3}
go=${GO:-go}
scratch=$(mktemp -d "${TMPDIR:-/tmp}/atomloom-reviewed-handoff.XXXXXX")
trap 'rm -rf "$scratch"' 0
trap 'exit 1' HUP INT TERM
unset PYTHONPATH
export PIP_CONFIG_FILE=/dev/null PIP_NO_INDEX=1 PIP_DISABLE_PIP_VERSION_CHECK=1

(
    cd "$repo"
    GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOFLAGS= \
        "$go" build -o "$scratch/atomloom" ./cmd/atomloom
)
mkdir -p "$scratch/src" "$scratch/wheels" "$scratch/consumer" \
    "$scratch/examples/new-open-items" "$scratch/examples/evaluated-worker-handoff"
cp "$repo/python/pyproject.toml" "$repo/python/README.md" "$scratch/src/"
"$python" -I - "$repo/python/atomloom" "$scratch/src/atomloom" <<'PYTHON'
from pathlib import Path
import shutil
import sys

source, staged = map(Path, sys.argv[1:])
if any(path.is_symlink() for path in source.rglob("*")):
    raise SystemExit("SDK must not contain symlinks")
shutil.copytree(source, staged, ignore=shutil.ignore_patterns("__pycache__", "*.pyc", "*.pyo", ".DS_Store"))
PYTHON
"$python" -I -m pip --isolated wheel --no-index --no-deps --no-build-isolation \
    --wheel-dir "$scratch/wheels" "$scratch/src"
"$python" -I -m venv "$scratch/venv"
"$scratch/venv/bin/python" -I -m pip --isolated install --no-index --no-deps --no-build-isolation \
    "$scratch"/wheels/atomloom-*.whl

cp "$repo/examples/new-open-items/flow.loom.json" "$scratch/examples/new-open-items/"
for fixture in goal.json oracle.json job.json native-review.json; do
    cp "$repo/examples/evaluated-worker-handoff/$fixture" "$scratch/examples/evaluated-worker-handoff/"
done
cp "$repo/examples/reviewed-assistant-handoff/preview.py" "$scratch/consumer/"
cd "$scratch/consumer"
"$scratch/venv/bin/python" -I preview.py "$scratch/atomloom" "$scratch/examples"
