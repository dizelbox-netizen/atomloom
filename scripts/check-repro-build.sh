#!/bin/sh
# Opt-in local reproducibility check for two clean native CLI builds.
set -eu

case "$#:${1-}" in
    0:) report=false ;;
    1:--report) report=true ;;
    *) printf 'Usage: %s [--report]\n' "${0##*/}" >&2; exit 2 ;;
esac
# Keep stdout empty until a complete report can be emitted.
exec 3>&1
if "$report"; then exec 1>&2; fi

resolve_tool() {
    binary=$(command -v "$1") || { printf 'FAIL: cannot locate %s\n' "$1" >&2; return 1; }
    case "$binary" in
        /*) printf '%s\n' "$binary" ;;
        */*) printf '%s/%s\n' "$(pwd -P)" "$binary" ;;
        *) printf 'FAIL: %s did not resolve to an executable path\n' "$1" >&2; return 1 ;;
    esac
}

go_bin=$(resolve_tool "${GO:-go}")
python_bin=$(resolve_tool "${PYTHON:-python3}")
repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
scratch=$(mktemp -d /tmp/atomloom-repro.XXXXXXXX)
trap 'rm -rf "$scratch"' 0
trap 'exit 1' HUP INT TERM

# Use a trusted checkout/toolchain and existing module cache only.
export GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local
export GOFLAGS=-mod=readonly CGO_ENABLED=0
export GOPRIVATE= GONOPROXY=none GONOSUMDB=none GOAUTH=off
unset GOCACHEPROG GOOS GOARCH GOEXPERIMENT GOAMD64 GOARM64 GOARM GO386 GORISCV64 GOLOONG64 GOMIPS GOMIPS64 GOWASM
"$go_bin" version
if "$report"; then
    (cd "$repo"; "$go_bin" env -json GOOS GOARCH GOHOSTOS GOHOSTARCH GOVERSION) > "$scratch/toolchain.json"
fi
# Copy exactly the main-module compiler inputs and embedded data, not the
# whole working tree. If this capture sees changes, retry on a quiet checkout.
"$python_bin" -I - "$repo" "$scratch" "$go_bin" "$report" <<'PY_STAGE'
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys

repo, work, go = map(Path, sys.argv[1:4])
report = sys.argv[4] == "true"
env = dict(os.environ, GOCACHE=str(work / "discovery-cache"))
fields = ("GoFiles", "CgoFiles", "CFiles", "CXXFiles", "MFiles", "HFiles",
          "FFiles", "SFiles", "SwigFiles", "SwigCXXFiles", "SysoFiles", "EmbedFiles")


def canonical(path):
    if (not path.is_absolute() or not path.is_relative_to(repo)
            or path.resolve(strict=True) != path):
        raise SystemExit("FAIL: noncanonical or outside-module build input")
    return path


def enumerate_files():
    stream = subprocess.check_output([go, "list", "-deps", "-json", "./cmd/atomloom"],
                                     cwd=repo, env=env, text=True)
    decoder = json.JSONDecoder()
    files = {Path("go.mod"), Path("go.sum")}
    found_cli = False
    pos = 0
    while pos < len(stream):
        if stream[pos].isspace():
            pos += 1
            continue
        package, pos = decoder.raw_decode(stream, pos)
        if not package.get("Module", {}).get("Main"):
            continue
        root = canonical(Path(package["Dir"]))
        found_cli |= root == repo / "cmd" / "atomloom" and bool(package.get("GoFiles"))
        for field in fields:
            for entry in package.get(field, ()):
                rel = Path(entry)
                if rel.is_absolute() or ".." in rel.parts:
                    raise SystemExit("FAIL: invalid relative compiler input")
                files.add(canonical(root / rel).relative_to(repo))
    if not found_cli:
        raise SystemExit("FAIL: main-module CLI package not found in compiler inputs")
    return sorted(files)


def source_bytes(rel):
    source = canonical(repo / rel)
    if not source.is_file():
        raise SystemExit("FAIL: compiler input is not a regular file")
    return source.read_bytes()


files = enumerate_files()
first = work / "candidate-a" / "source"
second = work / "different-path" / "candidate-b" / "source"
manifest = {}
for rel in files:
    data = source_bytes(rel)
    destination = first / rel
    destination.parent.mkdir(parents=True, exist_ok=True)
    destination.write_bytes(data)
    manifest[rel.as_posix()] = hashlib.sha256(data).hexdigest()

if files != enumerate_files() or any(
    hashlib.sha256(source_bytes(rel)).hexdigest() != manifest[rel.as_posix()] for rel in files
):
    raise SystemExit("FAIL: compiler files changed during staging; retry on a quiet checkout")

shutil.copytree(first, second)
for rel in files:
    expected = manifest[rel.as_posix()]
    for copy in (first, second):
        if hashlib.sha256((copy / rel).read_bytes()).hexdigest() != expected:
            raise SystemExit("FAIL: staged sources differ from captured compiler input")
digest = hashlib.sha256(json.dumps(manifest, sort_keys=True, separators=(",", ":")).encode()).hexdigest()
if report:
    (work / "source-report.json").write_text(json.dumps({
        "main_module_files": len(files), "manifest_sha256": digest
    }), encoding="utf-8")
print(f"Staged {len(files)} main-module build inputs; source manifest SHA-256: {digest}")
PY_STAGE

build() (
    cd "$1/source"
    printf '==> Native clean build: %s\n' "${1##*/}"
    GOCACHE="$1/fresh-build-cache" "$go_bin" build -trimpath -buildvcs=false -o "$1/atomloom" ./cmd/atomloom
)
a="$scratch/candidate-a"
b="$scratch/different-path/candidate-b"
build "$a"
build "$b"

"$python_bin" -I - "$scratch" "$a/atomloom" "$b/atomloom" "$report" <<'PY'
import hashlib
import json
from pathlib import Path
import subprocess
import sys

root, *binaries = map(Path, sys.argv[1:4])
report = sys.argv[4] == "true"
payloads = [binary.read_bytes() for binary in binaries]
digests = [hashlib.sha256(data).hexdigest() for data in payloads]
print("CLI SHA-256:", *digests)
if payloads[0] != payloads[1]:
    raise SystemExit("FAIL: different source roots or empty caches produced different CLI bytes")

formula = root / "smoke.json"
inputs = root / "smoke-inputs.json"
formula.write_text('''{
  "schema":1,"name":"repro","inputs":{"n":"int64"},
  "steps":[{"id":"add","use":"integer.add@1.0.0","with":{"left":{"ref":"inputs.n"},"right":{"value":1}}}],
  "outputs":{"result":{"ref":"steps.add"}}
}''', encoding="utf-8")
inputs.write_text('{"n":9223372036854775806}', encoding="utf-8")


def request(binary, *args):
    run = subprocess.run([binary, *args], capture_output=True, timeout=20)
    if run.returncode != 0 or run.stderr:
        raise SystemExit(f"FAIL: {args[0]}: {run.stderr!r}")
    return json.loads(run.stdout)


for binary in binaries:
    atom = request(binary, "atom", "integer.add@1.0.0")
    for k, v in {"name": "integer.add", "version": "1.0.0", "effect": "pure",
                 "inputs": {"left": "int64", "right": "int64"}, "output": "int64"}.items():
        if atom.get(k) != v:
            raise SystemExit(f"FAIL: expected pure integer.add signature, wrong {k}")
    result = request(binary, "run", formula, "--input", inputs)
    if result != {"result": 9223372036854775807} or type(result["result"]) is not int:
        raise SystemExit("FAIL: native execution lost the expected exact int64")
if report:
    toolchain = json.loads((root / "toolchain.json").read_text(encoding="utf-8"))
    goos, goarch, version = (toolchain[key] for key in ("GOOS", "GOARCH", "GOVERSION"))
    if (not all(isinstance(value, str) and value for value in (goos, goarch, version))
            or (goos, goarch) != (toolchain["GOHOSTOS"], toolchain["GOHOSTARCH"])):
        raise SystemExit("FAIL: expected native Go toolchain target")
    receipt = {
        "schema": 1,
        "source": json.loads((root / "source-report.json").read_text(encoding="utf-8")),
        "build": {
            "go_version": version, "target": f"{goos}/{goarch}", "cgo_enabled": False,
            "trimpath": True, "build_vcs": False, "fresh_native_builds": 2,
        },
        "artifact": {"sha256": digests[0], "bytes": len(payloads[0]), "pair_identical": True},
        "native_smoke": {"typed_pure_atom": True, "exact_int64": True},
    }
    (root / "report.json").write_text(json.dumps(receipt, separators=(",", ":")) + "\n", encoding="utf-8")
print("Reproducibility: identical native CLI bytes and successful execution in two fresh build roots.")
PY
if "$report"; then cat "$scratch/report.json" >&3; fi
