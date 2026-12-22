#!/bin/sh
# Local unsigned pilot only. No generated package survives this check.
set -eu
case "$#" in
    0) wheel=; wheel_pin= ;;
    4)
        [ "$1" = --sqlite-wheel ] && [ "$3" = --wheel-sha256 ] || exit 2
        wheel=$2; wheel_pin=$4
        case "$wheel" in /*.whl) ;; *) exit 2;; esac
        ;;
    *) printf 'Usage: %s [--sqlite-wheel ABS_WHEEL --wheel-sha256 PIN]\n' "${0##*/}" >&2; exit 2 ;;
esac
repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
go_bin=$(command -v "${GO:-go}")
python_bin=$(command -v "${PYTHON:-python3}")
case "$go_bin" in /*) ;; *) go_bin="$(pwd -P)/$go_bin";; esac
case "$python_bin" in /*) ;; *) python_bin="$(pwd -P)/$python_bin";; esac
work=$(mktemp -d)
trap 'rm -rf "$work"' 0
trap 'exit 1' HUP INT TERM
if [ -n "$wheel" ]; then
    "$python_bin" -I - "$wheel" "$wheel_pin" "$work" <<'WHEEL'
import hashlib, os, re, stat, sys
from pathlib import Path
path, pin, work = sys.argv[1:]
try:
    source = Path(path)
    if not re.fullmatch("[0-9a-f]{64}", pin):
        raise ValueError()
    fd = os.open(source, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK)
    with os.fdopen(fd, "rb") as handle:
        info = os.fstat(handle.fileno())
        cap = 8 << 20
        if not stat.S_ISREG(info.st_mode) or not 0 < info.st_size <= cap:
            raise ValueError()
        data = handle.read(cap + 1)
    if len(data) != info.st_size or hashlib.sha256(data).hexdigest() != pin:
        raise ValueError()
    staged = Path(work) / "wheel"
    staged.mkdir()
    (staged / source.name).write_bytes(data)
except (OSError, ValueError):
    sys.exit("FAIL: local wheel did not match the required file and SHA-256")
WHEEL
fi
export GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local GOAUTH=off
export GOFLAGS=-mod=readonly CGO_ENABLED=0 GOPRIVATE= GONOPROXY=none GONOSUMDB=none
unset GOOS GOARCH GOEXPERIMENT GOCACHEPROG
(
    cd "$repo"
    "$go_bin" build -trimpath -buildvcs=false -o "$work/cli" ./cmd/atomloom
)
"$python_bin" -I - "$repo" "$work" "$wheel_pin" <<'PY'
import hashlib
import io
import json
from pathlib import Path
import platform
import shutil
import subprocess
import sys
import zipfile

repo, work = map(Path, sys.argv[1:3])
wheel_pin = sys.argv[3]
binary = (work / "cli").read_bytes()
host = platform.system().lower()
name = "atomloom.exe" if host == "windows" else "atomloom"
sha = lambda data: hashlib.sha256(data).hexdigest()
manifest = {"schema": 1, "name": name, "bytes": len(binary), "sha256": sha(binary)}


def archive(content):
    stream = io.BytesIO()
    with zipfile.ZipFile(stream, "w", compression=zipfile.ZIP_STORED) as z:
        for entry, data, mode in (
            ("manifest.json", json.dumps(manifest, sort_keys=True, separators=(",", ":")).encode() + b"\n", 0o644),
            (name, content, 0o755),
        ):
            info = zipfile.ZipInfo(entry, (1980, 1, 1, 0, 0, 0))
            info.create_system = 3
            info.external_attr = (0o100000 | mode) << 16
            z.writestr(info, data)
    return stream.getvalue()


def consume(path):
    with zipfile.ZipFile(path) as z:
        if z.namelist() != ["manifest.json", name] or z.getinfo(name).file_size != len(binary):
            raise ValueError("unexpected pilot package layout")
        if z.getinfo("manifest.json").file_size > 4096:
            raise ValueError("oversize pilot manifest")
        meta = json.loads(z.read("manifest.json"))
        body = z.read(name)
        expected = {"schema": 1, "name": name, "bytes": len(body), "sha256": sha(body)}
        if meta != expected or type(meta["bytes"]) is not int or type(meta["schema"]) is not int:
            raise ValueError("pilot package manifest mismatch")
        return body


package = archive(binary)
if archive(binary) != package:
    raise SystemExit("FAIL: pilot archive assembly was not deterministic")
target = work / "atomloom-pilot.zip"
target.write_bytes(package)
changed = work / "changed.zip"
changed.write_bytes(archive(bytes([binary[0] ^ 1]) + binary[1:]))
try:
    consume(changed)
except ValueError:
    pass
else:
    raise SystemExit("FAIL: changed binary accepted")
consumer = work / "offline consumer"
consumer.mkdir()
cli = consumer / name
cli.write_bytes(consume(target))
cli.chmod(0o755)
receipt = subprocess.run(
    [sys.executable, "-I", repo / "scripts/check-native-workbench.py", cli, "--expect-os", host],
    cwd=consumer, capture_output=True, timeout=30, check=True,
)
native = json.loads(receipt.stdout)
if receipt.stderr or native["binary_sha256"] != manifest["sha256"] or native["full_golden_match"] is not True:
    raise SystemExit("FAIL: native consumer verification failed")
worker = subprocess.run(
    [sys.executable, "-I", repo / "scripts/check-native-worker.py", cli, "--expect-os", host],
    cwd=consumer, capture_output=True, timeout=90, check=True,
)
worker_receipt = json.loads(worker.stdout)
if worker.stderr or worker_receipt["binary_sha256"] != manifest["sha256"] or worker_receipt["exact_int64_jobs"] != 2:
    raise SystemExit("FAIL: native worker consumer verification failed")
extra = {}
if wheel_pin:
    fixture = consumer / "SQLite handoff"
    fixture.mkdir()
    for member in ("checkpoint_replay.py", "check.py", "expected.json", "flow.loom", "input.json",
                   "AtomLoom-Saved-SQLite-Index-Audit-Workspace.json"):
        shutil.copyfile(repo / "examples/sqlite-index-audit" / member, fixture / member)
    wheel, = (work / "wheel").iterdir()
    if sha(wheel.read_bytes()) != wheel_pin:
        raise SystemExit("FAIL: staged wheel changed")
    env = work / "venv"
    def offline(args, timeout):
        run = subprocess.run(args, cwd=consumer, stdin=subprocess.DEVNULL,
                             capture_output=True, timeout=timeout)
        if run.returncode:
            raise SystemExit("FAIL: SQLite package consumer stage failed")
        return run
    offline([sys.executable, "-I", "-m", "venv", env], 60)
    py = env / "bin/python"
    offline([py, "-I", "-m", "pip", "--isolated", "--disable-pip-version-check", "install",
             "--no-index", "--no-deps", "--no-build-isolation", "--no-cache-dir", wheel], 60)
    receipt = offline([py, "-I", "-B", fixture / "checkpoint_replay.py", cli, fixture], 60)
    expected = b"SQLite index audit: 3 steps; recovered committed revision 2; final revision 4 matches SQLite oracle.\n"
    if receipt.stdout != expected or receipt.stderr or sha(cli.read_bytes()) != manifest["sha256"]:
        raise SystemExit("FAIL: SQLite package consumer verification failed")
    extra = {"sqlite_index_checkpoint": True, "wheel_sha256": wheel_pin}
print(json.dumps({"schema": 1, "target": native["target"], "archive_sha256": sha(package),
                  "archive_bytes": len(package), "binary_sha256": manifest["sha256"],
                  "deterministic_assembly": True, "tampered_binary_rejected": True,
                  "native_workbench": True, "native_worker_jobs": 2, **extra}, separators=(",", ":")))
PY
