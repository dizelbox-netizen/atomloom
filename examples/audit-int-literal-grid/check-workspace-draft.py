"""Stock CLI witness: an explicitly selected grid draft becomes a Workspace."""
import hashlib
import json
import subprocess
import sys
from pathlib import Path
from tempfile import TemporaryDirectory


REQUEST = "e0ad61e28bf4ac5530baed68eb1b04b18c94d7e05376e2feedad312c7d720b30"
INCUMBENT = "32dcb092f147f4aac2abde78c08308fdf25d1d84a95c92cecb454728f4fb46be"
PLAN = "8ae1747de6d4b261599865f46c9675ab09eb068c17c09de5f18d2ebfdc93e946"
SAMPLE = b' {\r\n  "x": -9223372036854775808,\r\n  "y": 9223372036854775807\r\n }\r\n'


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def no_duplicate(pairs):
    obj = {}
    for key, value in pairs:
        assert key not in obj
        obj[key] = value
    return obj


def load(raw):
    assert raw.count(b"\n") == 1 and raw.endswith(b"\n")
    return json.loads(raw, object_pairs_hook=no_duplicate)


def main(cli, example):
    req, original = (example / "request.json").read_bytes(), (example / "incumbent.loom").read_bytes()
    assert sha(req) == REQUEST and sha(original) == INCUMBENT
    with TemporaryDirectory(prefix="atomloom-draft-workspace-") as tmp:
        root = Path(tmp)

        def put(name, raw):
            (root / name).write_bytes(raw)
            return sha(raw)

        def call(*args):
            return subprocess.run(
                [str(cli), *args], cwd=root, env={"HOME": tmp, "PATH": "/usr/bin:/bin"},
                stdin=subprocess.DEVNULL, capture_output=True, timeout=10,
            )

        def success(*args):
            result = call(*args)
            assert not result.returncode and not result.stderr, result.stderr
            return result.stdout

        def refuses(args, code):
            result = call(*args)
            assert result.returncode != 0 and not result.stdout
            assert load(result.stderr)["code"] == code

        put("request.json", req)
        put("incumbent.loom", original)
        binding = ["--expect-request", REQUEST, "--expect-file", INCUMBENT]
        report_raw = success("audit-int-literal-grid", "request.json", "incumbent.loom",
                             *binding, "--expect-incumbent", PLAN)
        report_pin = put("report.json", report_raw)
        trials = load(report_raw)["trials"]
        assert trials[1]["values"] == [-1, 1] and trials[1]["correct"] < trials[-1]["correct"]
        draft_raw = success("draft-int-literal-grid", "request.json", "incumbent.loom", "report.json",
                            *binding, "--expect-report", report_pin, "--expect-incumbent", PLAN,
                            "--first", "-1", "--second", "1")
        draft = load(draft_raw)
        selected = draft["candidate_plan"]
        assert selected == trials[1]["plan_hash"] and draft["values"] == [-1, 1]
        formula = draft_raw.partition(b',"formula":')[2][:-2]
        assert json.loads(formula) == draft["formula"]
        source = formula + b"\n"
        source_pin = put("candidate.json", source)
        input_pin = put("sample.json", SAMPLE)
        args = [
            "draft-workspace", "candidate.json", "sample.json", "--expect-file", source_pin,
            "--expect-plan", selected, "--expect-inputs", input_pin,
        ]
        output = success(*args)
        document = load(output)
        assert document == {
            "format": "atomloom.studio.workspace", "version": 1,
            "formula": source.decode("ascii"), "inputs": SAMPLE.decode("ascii"),
        }
        workspace_pin = put("result.workspace.json", output)
        contract = load(success("check-workspace", "result.workspace.json", "--expect-workspace", workspace_pin))
        detached = load(success("contract", "candidate.json"))
        assert contract == detached and contract["plan_hash"] == selected
        for index in (4, 6, 8):
            stale = args.copy()
            stale[index] = "0" * 64
            if index != 8:
                stale[2] = "must-not-open.json"
            refuses(stale, "conflict")
        for malformed in (b'{"x":-1,"x":-2,"y":2}', b'{"x":"-1","y":2}', b" \r\n"):
            bad = args.copy()
            bad[8] = put("sample.json", malformed)
            refuses(bad, "invalid_input")
        bad = args.copy()
        bad[4] = put("candidate.json", b" " + source)
        bad[2] = "must-not-open.json"
        refuses(bad, "invalid_input")
        print("report_sha256=" + report_pin)
        print("candidate_plan=" + selected)
        print("candidate_file_sha256=" + source_pin)
        print("explicit_sample_sha256=" + input_pin)
        print("workspace_sha256=" + workspace_pin)
        print("exact Workspace round trip; both signed extrema; seven refusals; only initial audit evaluates")


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: python3 -IB check.py ATOMLOOM EXAMPLE_DIR")
    main(Path(sys.argv[1]).resolve(strict=True), Path(sys.argv[2]).resolve(strict=True))
