from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory


def check(binary):
    root = Path(__file__).resolve().parent
    target, source = root / "target.loom", root / "definition.loom"
    old, detached = target.read_bytes(), source.read_bytes()
    with TemporaryDirectory(prefix="atomloom-nested-import-") as directory:
        work = Path(directory)

        def call(*args, error=None):
            child = subprocess.run([binary, *args], cwd=work, capture_output=True, timeout=10)
            if error is not None:
                assert child.returncode == 1 and child.stdout == b""
                assert json.loads(child.stderr)["code"] == error
                return None
            assert child.returncode == 0 and not child.stderr, (args[0], child.stderr)
            return json.loads(child.stdout)

        before = call("contract-text", target)
        selected = call("contract-text", source)
        key = "local.capacity@2.0.0"
        args = ["definition-import", "--profile", "v2", "--bundle", target, sha256(old).hexdigest(),
                "--entry-plan", before["plan_hash"], "--definition", source, sha256(detached).hexdigest(),
                "--definition-plan", selected["plan_hash"], "--operation", key]
        report = call(*args)
        assert report == {"schema": 1, "status": "draft", "formula": report["formula"], "operation": key,
                          "bundle_sha256": args[5], "source_sha256": args[10],
                          "entry_plan_sha256": args[7], "definition_plan_sha256": args[12]}
        assert report["formula"].encode().startswith(old) and not list(work.iterdir())
        draft = work / "draft.loom"
        draft.write_text(report["formula"])
        assert call("contract-text", draft) == before
        a, b, c = [call("compile-text", f) for f in (target, source, draft)]
        assert c == {"schema": 1, "entry": a["entry"],
                     "definitions": {**a["definitions"], **b["definitions"], key: b["entry"]}}
        assert call("run-text", draft) == {"result": {"units": 4}}

        # Test-only caller explicitly switches the route, not the importer.
        caller = work / "caller.loom"
        old_call = "let capacity=local.capacity@1.0.0();"
        assert report["formula"].count(old_call) == 1
        caller.write_text(report["formula"].replace(old_call,
                          "input upper:bool; let capacity=local.capacity@2.0.0(upper=$inputs.upper);", 1))
        for up, bound in [(False, -(1 << 63)), (True, (1 << 63) - 1)]:
            inputs = work / "input.json"
            inputs.write_text(json.dumps({"upper": up}))
            assert call("run-text", caller, "--input", inputs) == {"result": {"result": {"bound": bound}}}

        for index, replacement, code in [(2, "v1", "policy_denied"), (14, "local.capacity@1.0.0", "conflict"),
                                         (12, "0" * 64, "conflict"), (10, "0" * 64, "conflict")]:
            bad = args.copy()
            bad[index] = replacement
            call(*bad, error=code)
        assert (target.read_bytes(), source.read_bytes()) == (old, detached)
        print("PASS nested definition import, unchanged entry, retained branches, exact typed extrema.")


if __name__ == "__main__":
    check(Path(sys.argv[1]).resolve(strict=True))
