#!/bin/sh
# Opt-in Linux userspace smoke on an explicitly selected local Unix Docker socket.
# No image pull, network, host volumes, external services, or persistent image.
set -eu

if [ "$#" -ne 1 ]; then
    printf 'Usage: %s unix:///path/to/local/docker.sock\n' "${0##*/}" >&2
    exit 2
fi
case "$1" in
    unix:///*) endpoint=$1 ;;
    *) printf 'An explicit local Unix Docker socket is required.\n' >&2; exit 2 ;;
esac
if [ ! -S "${endpoint#unix://}" ]; then
    printf 'Local Docker socket is not available.\n' >&2
    exit 1
fi
docker_bin=$(command -v "${DOCKER:-docker}")
go_bin=$(command -v "${GO:-go}")
python_bin=$(command -v "${PYTHON:-python3}")
repo=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd -P)
scratch=$(mktemp -d /tmp/atomloom-linux-smoke.XXXXXXXX)
image=
mkdir "$scratch/docker-config" "$scratch/rootfs"
unset DOCKER_HOST DOCKER_CONTEXT DOCKER_TLS_VERIFY DOCKER_CERT_PATH DOCKER_API_VERSION
export DOCKER_CONFIG="$scratch/docker-config"

docker_local() { "$docker_bin" --host "$endpoint" "$@"; }
cleanup() {
    if [ -n "$image" ]; then docker_local image rm "$image" >/dev/null 2>&1 || :; fi
    rm -rf "$scratch"
}
trap cleanup 0
trap 'exit 1' HUP INT TERM
platform=$(docker_local version --format '{{.Server.Os}}/{{.Server.Arch}}')
case "$platform" in
    linux/amd64|linux/arm64) ;;
    *) printf 'Unsupported local Docker platform: %s\n' "$platform" >&2; exit 1 ;;
esac
export GOENV=off GOWORK=off GOPROXY=off GOSUMDB=off GOTOOLCHAIN=local CGO_ENABLED=0 GOFLAGS=-mod=readonly
export GOPRIVATE= GONOPROXY=none GONOSUMDB=none GOAUTH=off
unset GOCACHEPROG GOEXPERIMENT GOAMD64 GOARM64
cd "$repo"
GOOS=linux GOARCH="${platform#linux/}" "$go_bin" build -trimpath -buildvcs=false -o "$scratch/rootfs/atomloom" ./cmd/atomloom
GOOS=linux GOARCH="${platform#linux/}" "$go_bin" build -trimpath -buildvcs=false -o "$scratch/rootfs/event-smoke" ./scripts/testdata/linux_event_smoke.go
# The container runs as an unprivileged user regardless of the caller umask.
chmod 755 "$scratch/rootfs/atomloom" "$scratch/rootfs/event-smoke"
mkdir "$scratch/rootfs/fixture"
cp examples/workbench-capacity-app/app.json examples/workbench-capacity-app/app.lock.json \
    examples/workbench-capacity-app/replay.json "$scratch/rootfs/fixture/"
cp examples/text-filter/flow.loom "$scratch/rootfs/fixture/filter.loom"
cp examples/text-filter/flow.loom.json "$scratch/rootfs/fixture/filter.loom.json"
cp examples/text-filter/input.json "$scratch/rootfs/fixture/filter-input.json"
chmod 644 "$scratch/rootfs/fixture/filter.loom"
mkdir "$scratch/rootfs/fixture/sqlite-index"
"$python_bin" -I - "$repo/examples/sqlite-index-audit" "$scratch/rootfs/fixture/sqlite-index" <<'PY_SQLITE_FILES'
from hashlib import sha256
import json
from pathlib import Path
import sys
source, staged = map(Path, sys.argv[1:])
files = {
    "flow.loom": "2919ce480781e9636ce82fd6a0e3fa95e4707405e14d8e5898d20c793f4757a6",
    "input.json": "9eead2379e5308a7988b7e463503e4fed44250e4177808001d662df47b1dfaf4",
    "expected.json": "dbb4f3507154b98a8944d21b9be0f068b3cc49633400ccc3838de5bd5e1b45ec",
    "AtomLoom-Saved-SQLite-Index-Audit-Workspace.json": "4a59f3ee7e3162635a05f89d2e79679b1ad6e12bb827471363d8fd9ce8c9d7f4",
}
for name, pin in files.items():
    with (source / name).open("rb") as fixture:
        data = fixture.read(65537)
    if len(data) > 65536 or sha256(data).hexdigest() != pin:
        raise SystemExit("SQLite index fixture hash mismatch")
    target = "workspace.json" if name.startswith("AtomLoom-") else name
    (staged / target).write_bytes(data)
workspace = (staged / "workspace.json").read_bytes()
doc = json.loads(workspace)
assert doc["formula"].encode() == (staged / "flow.loom").read_bytes()
assert doc["inputs"].encode() == (staged / "input.json").read_bytes()
(staged / "workspace-changed.json").write_bytes(workspace + b"\n")
PY_SQLITE_FILES
chmod 755 "$scratch/rootfs/fixture/sqlite-index"
chmod 644 "$scratch/rootfs/fixture/sqlite-index/"*
cp "$scratch/rootfs/fixture/app.json" "$scratch/rootfs/fixture/changed.json"
printf '\n' >> "$scratch/rootfs/fixture/changed.json"
# Only public synthetic fixture bytes are copied into the offline image.
"$python_bin" -I - "$repo/examples" "$scratch/rootfs/fixture/workspace.json" <<'PY'
import json
from pathlib import Path
import sys

examples = Path(sys.argv[1])
pending = json.loads((examples / "evaluated-worker-handoff" / "job.json").read_bytes())
source = (examples / "new-open-items" / "flow.loom.json").read_text(encoding="utf-8")
Path(sys.argv[2]).write_text(json.dumps({
    "format": "atomloom.studio.workspace", "version": 1,
    "formula": source, "inputs": json.dumps(pending["input"], separators=(",", ":")),
}), encoding="utf-8")
PY
workspace_sha=$("$python_bin" -I - "$scratch/rootfs/fixture/workspace.json" <<'PY'
from hashlib import sha256
from pathlib import Path
import sys
source = Path(sys.argv[1])
raw = source.read_bytes()
changed = raw.replace(b"9223372036854775807", b"9223372036854775806", 1)
assert raw != changed
source.with_name("workspace-changed.json").write_bytes(changed)
print(sha256(raw).hexdigest())
PY
)
chmod 755 "$scratch/rootfs/fixture"
chmod 644 "$scratch/rootfs/fixture/"*.json
image=$(tar -C "$scratch/rootfs" -cf - atomloom event-smoke fixture | docker_local import --platform "$platform" -)
case "$image" in sha256:*) ;; *) printf 'No local image ID returned.\n' >&2; image=; exit 1 ;; esac

docker_local run --rm -i --pull never --network none --read-only --cap-drop ALL \
    --security-opt no-new-privileges --user 65534:65534 --memory 128m --pids-limit 64 \
    --entrypoint /atomloom "$image" invoke >"$scratch/result.json" <<'JSON'
{"protocol":1,"request_id":"isolated-linux","op":"run","payload":{"formula":{"schema":1,"name":"linux_smoke","inputs":{"n":"int64"},"steps":[{"id":"add","use":"integer.add@1.0.0","with":{"left":{"ref":"inputs.n"},"right":{"value":0}}}],"outputs":{"n":{"ref":"steps.add"}}},"inputs":{"n":-9223372036854775808}}}
JSON
"$python_bin" -I - "$scratch/result.json" "$platform" <<'PY'
import json
from pathlib import Path
import sys
result=json.loads(Path(sys.argv[1]).read_text(encoding="utf-8"))
assert result["protocol"] == 1 and result["request_id"] == "isolated-linux"
assert result["state"] == "completed" and result["outputs"] == {"n": -(1 << 63)}
print(f"Linux userspace execution passed in the local {sys.argv[2]} container; exact int64 preserved.")
PY
docker_local run --rm --pull never --network none --read-only --cap-drop ALL \
    --security-opt no-new-privileges --user 65534:65534 --memory 128m --pids-limit 64 \
    --tmpfs /tmp:rw,noexec,nodev,nosuid,size=8m,mode=1777 --entrypoint /event-smoke "$image"
run_app_replay() {
    docker_local run --rm --pull never --network none --read-only --cap-drop ALL \
        --security-opt no-new-privileges --user 65534:65534 --memory 128m --pids-limit 64 \
        --entrypoint /atomloom "$image" replay-app "$1" /fixture/replay.json --lock /fixture/app.lock.json
}
run_app_replay /fixture/app.json >"$scratch/app-replay.json"
if run_app_replay /fixture/changed.json >"$scratch/app-changed-out.json" 2>"$scratch/app-changed-error.json"; then
    printf 'Changed synthetic app passed its original lock.\n' >&2
    exit 1
else
    test "$?" -eq 1
fi
"$python_bin" -I - "$scratch" <<'PYTHON'
import json
from pathlib import Path
import sys

p = Path(sys.argv[1])
assert json.loads((p / "app-replay.json").read_bytes()) == {"passed": True, "cases": 5, "mismatches": []}
assert not (p / "app-changed-out.json").read_bytes()
assert json.loads((p / "app-changed-error.json").read_bytes())["code"] == "conflict"
print("Locked app on Linux: 5 JSON and HTML route cases; changed manifest rejected before replay; no listener.")
PYTHON
run_workspace() {
    docker_local run --rm --pull never --network none --read-only --cap-drop ALL \
        --security-opt no-new-privileges --user 65534:65534 --memory 128m --pids-limit 64 \
        --entrypoint /atomloom "$image" "$@"
}
# The CLI checks the workspace across distinct process invocations.
workspace_pin=11f90d463b86ee3e0b69e18cfa31fb762ba0fbae424ea056fbeb946a63550914
run_workspace check-workspace /fixture/workspace.json --expect-workspace "$workspace_sha" >"$scratch/workspace-check.json"
run_workspace run-workspace /fixture/workspace.json --expect-plan "$workspace_pin" --expect-workspace "$workspace_sha" >"$scratch/workspace-run.json"
wrong_pin=0000000000000000000000000000000000000000000000000000000000000000
if run_workspace run-workspace /fixture/workspace.json --expect-plan "$wrong_pin" --expect-workspace "$workspace_sha" >"$scratch/workspace-bad-out.json" 2>"$scratch/workspace-bad-error.json"; then
    printf 'Wrong workspace plan unexpectedly ran.\n' >&2
    exit 1
else
    test "$?" -eq 1
fi
run_workspace check-workspace /fixture/workspace-changed.json >"$scratch/workspace-changed-check.json"
if run_workspace run-workspace /fixture/workspace-changed.json --expect-plan "$workspace_pin" --expect-workspace "$workspace_sha" >"$scratch/workspace-changed-out.json" 2>"$scratch/workspace-changed-error.json"; then
    printf 'Edited workspace unexpectedly ran under the original file pin.\n' >&2
    exit 1
else
    test "$?" -eq 1
fi
"$python_bin" -I - "$scratch" "$repo/examples/evaluated-worker-handoff/job.json" "$workspace_pin" <<'PY'
import json
from pathlib import Path
import sys
root, source, pin = Path(sys.argv[1]), Path(sys.argv[2]), sys.argv[3]
def read(name):
    return json.loads((root / name).read_bytes())
assert read("workspace-check.json")["plan_hash"] == pin
assert read("workspace-run.json") == json.loads(source.read_bytes())["expected"]
assert not (root / "workspace-bad-out.json").read_bytes()
assert read("workspace-bad-error.json")["code"] == "invalid_version"
assert read("workspace-changed-check.json")["plan_hash"] == pin
assert not (root / "workspace-changed-out.json").read_bytes()
assert read("workspace-changed-error.json")["code"] == "conflict"
print("Studio workspace on Linux: exact two records; stale plan and edited bytes rejected before execution.")
PY
sqlite_dir=/fixture/sqlite-index
sqlite_plan=ff94576aa44ad83fbef7be86582b9cc8501ce2acfff1fadf087027c00c21c66d
sqlite_sha=4a59f3ee7e3162635a05f89d2e79679b1ad6e12bb827471363d8fd9ce8c9d7f4
run_workspace contract-text "$sqlite_dir/flow.loom" >"$scratch/sqlite-contract.json"
run_workspace run-text "$sqlite_dir/flow.loom" --input "$sqlite_dir/input.json" >"$scratch/sqlite-text.json"
run_workspace run-workspace "$sqlite_dir/workspace.json" --expect-plan "$sqlite_plan" --expect-workspace "$sqlite_sha" >"$scratch/sqlite-workspace.json"
if run_workspace run-workspace "$sqlite_dir/workspace.json" --expect-plan "$wrong_pin" --expect-workspace "$sqlite_sha" >"$scratch/sqlite-wrong-plan.json" 2>"$scratch/sqlite-wrong-plan.err"; then
    printf 'SQLite workspace accepted a wrong plan pin.\n' >&2; exit 1
else
    test "$?" -eq 1
fi
if run_workspace run-workspace "$sqlite_dir/workspace-changed.json" --expect-plan "$sqlite_plan" --expect-workspace "$sqlite_sha" >"$scratch/sqlite-stale-file.json" 2>"$scratch/sqlite-stale-file.err"; then
    printf 'SQLite workspace accepted edited bytes under the original pin.\n' >&2; exit 1
else
    test "$?" -eq 1
fi
"$python_bin" -I - "$scratch" "$sqlite_plan" <<'PY_SQLITE_RESULT'
import json
from pathlib import Path
import sys
p, pin = Path(sys.argv[1]), sys.argv[2]
assert json.loads((p / "sqlite-contract.json").read_bytes())["plan_hash"] == pin
text = (p / "sqlite-text.json").read_bytes()
assert (p / "sqlite-workspace.json").read_bytes() == text
expected = json.loads((p / "rootfs/fixture/sqlite-index/expected.json").read_bytes())
assert json.loads(text) == expected and len(expected["changes"]) == 2
for stem, code in (("wrong-plan", "invalid_version"), ("stale-file", "conflict")):
    assert not (p / f"sqlite-{stem}.json").read_bytes()
    assert json.loads((p / f"sqlite-{stem}.err").read_bytes())["code"] == code
print("SQLite index audit on Linux: text and exact pinned Workspace matched 2 change witnesses; wrong plan and stale bytes refused.")
PY_SQLITE_RESULT
run_workspace inspect-interval 100 140 10 --policy catch_up --limit 2 >"$scratch/interval.json"
if run_workspace inspect-interval 9223372036854775807 9223372036854775807 1 --policy skip --limit 1 >"$scratch/interval-overflow.json" 2>"$scratch/interval-error.json"; then
    printf 'An overflowing synthetic interval unexpectedly passed.\n' >&2
    exit 1
else
    test "$?" -eq 1
fi
"$python_bin" -I - "$scratch" <<'PY_INTERVAL'
import json
from pathlib import Path
import sys
p = Path(sys.argv[1])
assert json.loads((p / "interval.json").read_bytes()) == {"due": [100, 110], "skipped": 0, "next_due": 120, "remaining": 3}
assert not (p / "interval-overflow.json").read_bytes()
assert json.loads((p / "interval-error.json").read_bytes())["code"] == "limit"
print("Interval preview on Linux: exact bounded catch-up and overflow refusal.")
PY_INTERVAL
run_workspace run-text /fixture/filter.loom --input /fixture/filter-input.json >"$scratch/filter-text.json"
run_workspace run /fixture/filter.loom.json --input /fixture/filter-input.json >"$scratch/filter-json.json"
cmp "$scratch/filter-text.json" "$scratch/filter-json.json"
"$python_bin" -I - "$scratch/filter-json.json" "$repo/examples/text-filter/expected.json" <<'PY_FILTER'
import json
from pathlib import Path
import sys
got, expected = (json.loads(Path(p).read_bytes()) for p in sys.argv[1:])
assert got == expected and all(type(row["count"]) is int for row in got["kept"])
print("FILTER on Linux: text and portable JSON exact bytes, duplicates and signed int64 bounds.")
PY_FILTER
lock_sha=$("$python_bin" -I -c 'import hashlib,sys; print(hashlib.sha256(open(sys.argv[1],"rb").read()).hexdigest())' "$scratch/rootfs/fixture/app.lock.json")
app_plan=11209284eed38a3d01c2bb8ba8c5b7c696486d2e0c2ca82dd8963e0dd9c7cf15
"$python_bin" -I - "$scratch/rootfs/fixture/replay.json" >"$scratch/app-invoke-input.json" <<'PY_APP_INPUT'
import json
from pathlib import Path
import sys
case = json.loads(Path(sys.argv[1]).read_bytes())["cases"][2]
assert case["target"] == "/api/violations" and case["method"] == "POST"
print(json.dumps(case["input"]))
PY_APP_INPUT
run_app_invoke() {
    docker_local run --rm -i --pull never --network none --read-only --cap-drop ALL \
        --security-opt no-new-privileges --user 65534:65534 --memory 128m --pids-limit 64 \
        --entrypoint /atomloom "$image" app-invoke /fixture/app.json POST /api/violations \
        --lock /fixture/app.lock.json --lock-sha256 "$1" --expect-plan "$app_plan"
}
run_app_invoke "$lock_sha" <"$scratch/app-invoke-input.json" >"$scratch/app-invoke.json"
if run_app_invoke "$wrong_pin" <"$scratch/app-invoke-input.json" >"$scratch/app-invoke-bad.json" 2>"$scratch/app-invoke-error.json"; then
    printf 'Wrong app lock unexpectedly invoked.\n' >&2
    exit 1
else
    test "$?" -eq 1
fi
"$python_bin" -I - "$scratch" <<'PY_APP_INVOKE'
import json
from pathlib import Path
import sys
p = Path(sys.argv[1])
assert (p / "app-invoke.json").read_bytes() == (
    b'{"rows":[{"capacity":9223372036854775806,"demand":9223372036854775807,'
    b'"end":8,"excess":1,"start":0}]}\n'
)
assert not (p / "app-invoke-bad.json").read_bytes()
assert json.loads((p / "app-invoke-error.json").read_bytes())["code"] == "conflict"
print("Locked app-invoke on Linux: exact typed stdin result and stale lock refused; no listener.")
PY_APP_INVOKE
# Author an exact nested portable job on the host and hand it across only via stdin.
case "$(uname -s)/$(uname -m)/$platform" in
    Darwin/arm64/linux/arm64)
        host_cli="$scratch/atomloom-host"
        GOOS=darwin GOARCH=arm64 "$go_bin" build -trimpath -buildvcs=false -o "$host_cli" ./cmd/atomloom
        source_sha=47c67145f1b2f6df5ac612b359f2e30e5d67d9d8c09db9a1b664416294a13d1a
        input_sha=4c8b0914a3cab3faf380c7f90a3ed1f6b9c7b1a70f30fbfc7f822082b266024b
        worker_sha=b7176f9992a48252b12512fe412bba3f432ac5cd21f72bc6e8eef27388ef0ffb
        worker_plan=6ad1bb4e39a21454c98a9a88eda0e3069bea30f505dc6ccdd15d4aa69b3707c8
        "$python_bin" -I - "$repo/examples/checkpoint-fold-scan" "$scratch" "$source_sha" "$input_sha" <<'PY_SOURCE'
import hashlib
from pathlib import Path
import sys
fixture, scratch = map(Path, sys.argv[1:3])
for source, dest, pin in (("flow.loom", "worker.loom", sys.argv[3]), ("input.json", "worker-input.json", sys.argv[4])):
    raw = (fixture / source).read_bytes()
    if hashlib.sha256(raw).hexdigest() != pin:
        raise SystemExit("reviewed portable Worker source or input changed")
    (scratch / dest).write_bytes(raw)
PY_SOURCE
        "$host_cli" compile-text "$scratch/worker.loom" >"$scratch/worker-formula.json"
        "$host_cli" validate "$scratch/worker-formula.json" >"$scratch/worker-plan.json"
        "$python_bin" -I - "$scratch" "$worker_sha" "$worker_plan" <<'PY_JOB'
import hashlib
import json
from pathlib import Path
import sys
p = Path(sys.argv[1])
def read(name):
    return json.loads((p / name).read_bytes())
if read("worker-plan.json")["hash"] != sys.argv[3]:
    raise SystemExit("compiled portable Worker plan does not match its reviewed pin")
job = {"schema": 1, "id": "portable-stocktake", "max_attempts": 2, "formula": read("worker-formula.json"),
       "inputs": read("worker-input.json")}
raw = json.dumps(job, ensure_ascii=False, separators=(",", ":"), sort_keys=True).encode("utf-8")
if hashlib.sha256(raw).hexdigest() != sys.argv[2]:
    raise SystemExit("portable Worker job does not match its reviewed pin")
(p / "worker-job.json").write_bytes(raw)
PY_JOB
        run_linux_worker() {
            docker_local run --rm -i --pull never --network none --read-only --cap-drop ALL \
                --security-opt no-new-privileges --user 65534:65534 --memory 128m --pids-limit 64 \
                --tmpfs /tmp:rw,noexec,nodev,nosuid,size=8m,mode=1777 \
                --entrypoint /atomloom "$image" worker-run-job --sha256 "$1" --expect-plan "$2"
        }
        "$host_cli" worker-run-job --sha256 "$worker_sha" --expect-plan "$worker_plan" \
            <"$scratch/worker-job.json" >"$scratch/worker-mac.json"
        run_linux_worker "$worker_sha" "$worker_plan" <"$scratch/worker-job.json" >"$scratch/worker-linux.json"
        cmp "$scratch/worker-mac.json" "$scratch/worker-linux.json"
        if run_linux_worker "$wrong_pin" "$worker_plan" <"$scratch/worker-job.json" >"$scratch/worker-bad-file.json" 2>"$scratch/worker-bad-file-error.json"; then
            printf 'Stale Worker byte pin unexpectedly passed.\n' >&2; exit 1
        else
            test "$?" -eq 1
        fi
        if run_linux_worker "$worker_sha" "$wrong_pin" <"$scratch/worker-job.json" >"$scratch/worker-bad-plan.json" 2>"$scratch/worker-bad-plan-error.json"; then
            printf 'Stale Worker plan pin unexpectedly passed.\n' >&2; exit 1
        else
            test "$?" -eq 1
        fi
        "$python_bin" -I - "$scratch" "$worker_sha" "$worker_plan" <<'PY_WORKER'
import json
from pathlib import Path
import sys
p = Path(sys.argv[1])
assert json.loads((p / "worker-linux.json").read_bytes()) == {
    "job": "portable-stocktake", "sha256": sys.argv[2], "plan_sha256": sys.argv[3],
    "outputs": {"balance": 9223372036854775806,
                "balances": [9223372036854775805, 9223372036854775807, 9223372036854775806]},
}
for field in ("file", "plan"):
    assert not (p / f"worker-bad-{field}.json").read_bytes()
    assert json.loads((p / f"worker-bad-{field}-error.json").read_bytes())["code"] == "conflict"
print("Portable Worker handoff: Mac-authored nested bundle, identical exact macOS/Linux receipts, stale pins refused.")
PY_WORKER
        ;;
    *) printf 'SKIP: Mac/arm64 to local Linux/arm64 portable Worker proof requires that exact environment pair.\n' ;;
esac
docker_local image rm "$image" >/dev/null
image=
