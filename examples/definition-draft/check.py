"""Verify a stock compile-only definition detachment on this synthetic kit."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory


ROOT = Path(__file__).resolve().parent
KEY = "local.select_bound@1.0.0"


def check(binary):
    bundle = ROOT / "bundle.loom"
    reference = ROOT / "reviewed-definition.loom"
    source = bundle.read_bytes()
    with TemporaryDirectory(prefix="atomloom-definition-draft-") as scratch:
        work = Path(scratch)

        def call(op, *args, error=None):
            child = subprocess.run([binary, op, *args], cwd=work, capture_output=True, timeout=10)
            if error is not None:
                assert child.returncode == 1 and child.stdout == b"", op
                assert json.loads(child.stderr)["code"] == error, (op, child.stderr)
                return None
            assert child.returncode == 0 and not child.stderr, (op, child.stderr)
            return child.stdout

        entry = json.loads(call("contract-text", bundle))
        selected = json.loads(call("contract-text", reference))
        source_pin = sha256(source).hexdigest()
        entry_pin = entry["plan_hash"]
        definition_pin = selected["plan_hash"]
        assert entry_pin != definition_pin

        original = ["--profile", "v1", "--bundle", bundle, source_pin,
                    "--entry-plan", entry_pin, "--operation", KEY]
        named = json.loads(call("definition-contract", *original))
        assert named == {"schema": 1, "bundle_sha256": source_pin,
                         "entry_plan_sha256": entry_pin, "operation": KEY, "contract": selected}
        for index, value, error in [(4, "0"*64, "conflict"), (6, "0"*64, "conflict"),
                                    (8, "local.select_bound@2.0.0", "invalid_input"),
                                    (8, "object.get_int64@1.0.0", "invalid_input")]:
            bad = original.copy()
            bad[index] = value
            call("definition-contract", *bad, error=error)
        assert list(work.iterdir()) == [] and bundle.read_bytes() == source

        options = ["--profile", "v1", "--source", bundle, source_pin,
                   "--entry-plan", entry_pin, "--operation", KEY, "--definition-plan", definition_pin]
        reply = json.loads(call("definition-draft", *options))
        assert set(reply) == {"schema", "status", "formula", "operation", "source_sha256",
                              "entry_plan_sha256", "definition_plan_sha256"}
        assert reply == {"schema": 1, "status": "draft", "formula": reply["formula"], "operation": KEY,
                         "source_sha256": source_pin, "entry_plan_sha256": entry_pin,
                         "definition_plan_sha256": definition_pin}
        assert "unrelated-fixture-marker" not in reply["formula"]
        assert "report_with_note" not in reply["formula"]
        assert bundle.read_bytes() == source and list(work.iterdir()) == []

        # Only the checker explicitly saves and runs this reviewed draft.
        detached = work / "detached.loom"
        detached.write_bytes(reply["formula"].encode())
        compiled = json.loads(call("compile-text", detached))
        assert set(compiled["definitions"]) == {"local.lower@1.0.0", "local.upper@1.0.0"}
        assert compiled == json.loads(call("compile-text", reference))
        assert json.loads(call("contract-text", detached)) == selected
        for high, bound in [(False, -(1 << 63)), (True, (1 << 63) - 1)]:
            inputs = work / "sample.json"
            inputs.write_text(json.dumps({"upper": high}))
            assert json.loads(call("run-text", detached, "--input", inputs)) == {"result": {"bound": bound}}

        for idx in (4, 6, 10):
            bad = options.copy()
            bad[idx] = "0" * 64
            call("definition-draft", *bad, error="conflict")
        changed = work / "changed.loom"
        changed.write_bytes(b"# formatting drift only\n" + source)
        assert json.loads(call("contract-text", changed)) == entry
        bad = options.copy()
        bad[3] = changed
        call("definition-draft", *bad, error="conflict")

        print(f"PASS definition detach; source={source_pin} entry={entry_pin} definition={definition_pin}")


if __name__ == "__main__":
    check(Path(sys.argv[1]).resolve(strict=True))
