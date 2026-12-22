"""Reuse a checked named calculation through two independent detached Workspaces."""
import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile

ORIGINAL = "local.archive_replay@1.0.0"
LEAF = "local.archive.replay@1.0.0"
PACK = "local.archive@1.0.0"
EXPECTED_PINS = {
    "leaf_plan": "582a21742c919307c9826ace0d41c4014ca6d8c26fbc539fd814f2080a5de9b2",
    "base_pack": "f8952cf858acbc482f728f77adc19c97c6edadf3c6b143cf1df393ac3de2ee3e",
    "cutoff": (
        "8aa05e961c5f3b8d3cdd7d125b2c7b8509d1184337deaca6cd219418b8541d15",
        "741ab7888d746987e2656cd2b8a1bc0196131c392f762500f1b125f7c738bd4a",
        "bc449e1700679b67380ccdeac7a2d31e10db375e8027599b16f4cf9ae0deca1c",
    ),
    "provenance": (
        "5952f3480047c13f5606e5f68f77465da62e90ccee423ea7015151291847ac3e",
        "029d26abe2bded31c8b2a50575aa10fc4eab36a0cb4c87ecafe8317f4e917c3b",
        "238b1944520c3f74825e3bbb2d92682881bde73a87179536177a40520739efbf",
    ),
}


def encoded(value):
    return json.dumps(value, ensure_ascii=False, separators=(",", ":")).encode("utf-8")


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def require(condition, message):
    if not condition:
        raise SystemExit(message)


def proof(binary, examples, work):
    def cli(*args, error=None):
        reply = subprocess.run(
            [binary, *args], cwd=work, stdin=subprocess.DEVNULL,
            capture_output=True, timeout=15, check=False,
        )
        if error is not None:
            require(reply.returncode == 1 and not reply.stdout
                    and json.loads(reply.stderr)["code"] == error, f"unexpected refusal: {args[0]}")
        else:
            require(reply.returncode == 0 and not reply.stderr, f"native command failed: {args[0]}")
        return reply.stdout

    def put(name, content):
        result = work / name
        with result.open("xb") as stream:
            stream.write(content)
        return result

    hist = examples / "two-revision-worker-replay"
    bundle = json.loads(cli("compile-text", hist / "historical.loom"))
    leaf = cli("compile-text", hist / "flow.loom")
    require(bundle["definitions"][ORIGINAL] == json.loads(leaf), "named compiled definition differs")
    selected = put("selected.json", encoded(bundle["definitions"][ORIGINAL]))
    leaf_doc = put("leaf.json", leaf)
    # Node identity comes from the actual bundle definition selected by key,
    # not a parallel hand-copied Loom body or a source regex.
    contract = json.loads(cli("contract", selected))
    require(contract == json.loads(cli("contract", leaf_doc)), "named typed contract or plan differs")
    leaf_plan = EXPECTED_PINS["leaf_plan"]
    require(contract["plan_hash"] == leaf_plan, "reviewed named plan changed")
    base_pack = work / "archive.pack.json"
    cli("pack-wrap", leaf_doc, "--id", PACK, "--operation", LEAF,
        "--expect-plan", leaf_plan, "--out", base_pack)
    base_pin = EXPECTED_PINS["base_pack"]
    require(sha(base_pack.read_bytes()) == base_pin, "reviewed pack bytes changed")
    base_flags = ["--pack", base_pack, base_pin]
    exported_leaf = put("leaf-export.json", cli("hub-export", LEAF, *base_flags))
    require(json.loads(cli("contract", exported_leaf)) == contract, "Hub leaf changed plan or ports")

    maximum = 9223372036854775807
    baseline = {"series": "m", "observed": 2, "published": 3, "value": maximum, "source": "initial"}
    updated = {**baseline, "published": 10, "source": "reviewed"}
    callers = (
        (
            "cutoff", """loom 1;
formula publication_cutoff;
input decisions:records;
input releases:records;
let replay=local.archive.replay@1.0.0(decisions=$inputs.decisions,releases=$inputs.releases);
let rows=object.get_records@1.0.0(object=$steps.replay,field="evidence");
output before_correction=$steps.rows;
""",
            {"decisions": [{"id": "pre", "series": "m", "at": 9}],
             "releases": [baseline, {**updated, "value": 8}]},
            {"before_correction": [{"id": "pre", "source": "initial", "value": maximum}]},
        ),
        (
            "provenance", """loom 1;
formula changed_provenance;
input decisions:records;
input first:records;
input second:records;
let original=local.archive.replay@1.0.0(decisions=$inputs.decisions,releases=$inputs.first);
let revised=local.archive.replay@1.0.0(decisions=$inputs.decisions,releases=$inputs.second);
let before=object.get_records@1.0.0(object=$steps.original,field="evidence");
let after=object.get_records@1.0.0(object=$steps.revised,field="evidence");
output original=$steps.before;
output revised=$steps.after;
""",
            {"decisions": [{"id": "boundary", "series": "m", "at": 10}],
             "first": [baseline], "second": [baseline, updated]},
            {"original": [{"id": "boundary", "source": "initial", "value": maximum}],
             "revised": [{"id": "boundary", "source": "reviewed", "value": maximum}]},
        ),
    )
    workspace_runs = []
    for name, authored, sample, expected in callers:
        source = put(name + ".loom", authored.encode())
        canonical = put(name + ".json", cli("compile-text", source, "--pack", base_pack, base_pin))
        plan, ws_pin, output_pin = EXPECTED_PINS[name]
        linked = json.loads(cli("contract", canonical, "--pack", base_pack, base_pin))
        require(linked["plan_hash"] == plan, "reviewed caller plan changed")
        spec = f"local.{name}@1.0.0"
        operation = f"local.{name}.review@1.0.0"
        pack = work / (name + ".pack.json")
        cli("pack-wrap", canonical, "--id", spec, "--operation", operation,
            "--expect-plan", plan, "--out", pack, *base_flags)
        flags = ["--pack", pack, sha(pack.read_bytes()), *base_flags]
        sample_file = put(name + ".input.json", encoded(sample) + b"\r\n")
        workspace = cli("hub-export", operation, *flags, "--expect-plan", plan,
                        "--workspace-inputs", sample_file)
        cli("hub-export", operation, *flags, "--expect-plan", "0" * 64,
            "--workspace-inputs", sample_file, error="conflict")
        cli("hub-export", operation, *flags[:-1], "0" * 64, error="conflict")
        payload = json.loads(workspace)
        definitions = json.loads(payload["formula"])["definitions"]
        require(definitions == {LEAF: json.loads(leaf)}, "detached plan changed reused closure")
        require(payload["inputs"].encode() == sample_file.read_bytes(), "sample bytes changed")
        require(sha(workspace) == ws_pin and sha(encoded(expected)) == output_pin,
                "reviewed workspace or expected bytes changed")
        ws = put(name + ".workspace.json", workspace)
        workspace_runs.append((ws, plan, ws_pin, expected))
        pack.unlink()

    base_pack.unlink()
    require(not list(work.glob("*.pack.json")), "source packs still present")
    for path, plan, ws_pin, expected in workspace_runs:
        checked = json.loads(cli("check-workspace", path, "--expect-workspace", ws_pin))
        require(checked["plan_hash"] == plan, "detached contract plan changed")
        result = json.loads(cli("run-workspace", path, "--expect-plan", plan, "--expect-workspace", ws_pin))
        require(result == expected, "detached result disagrees with independent expected rows")
        cli("run-workspace", path, "--expect-plan", plan, "--expect-workspace", "0" * 64, error="conflict")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: check.py TRUSTED_ATOMLOOM EXAMPLES_DIR")
    cli_path, examples_dir = (Path(v).resolve(strict=True) for v in sys.argv[1:])
    with tempfile.TemporaryDirectory(prefix="atomloom-named-reuse-") as directory:
        proof(cli_path, examples_dir, Path(directory))
    print("One named operation reused in two detached Workspaces (cutoff and provenance).")
