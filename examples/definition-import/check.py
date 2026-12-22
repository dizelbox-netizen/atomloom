"""Reproduce the compile-only import with only the two owned fixtures."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory


ROOT = Path(__file__).resolve().parent
KEY = "local.capacity@2.0.0"
PREVIOUS = "local.capacity@1.0.0"


def check(binary):
    target, definition = (ROOT / filename for filename in ("target.loom", "definition.loom"))
    target_raw, definition_raw = target.read_bytes(), definition.read_bytes()
    with TemporaryDirectory(prefix="atomloom-definition-import-") as temp:
        work = Path(temp)

        def call(op, *args, error=None):
            child = subprocess.run([binary, op, *args], cwd=work, capture_output=True, timeout=10)
            if error is not None:
                assert child.returncode == 1 and child.stdout == b"", op
                assert json.loads(child.stderr)["code"] == error, op
                return None
            assert child.returncode == 0 and not child.stderr, (op, child.stderr)
            return child.stdout

        def contract(path):
            return json.loads(call("contract-text", path))

        entry, selected = contract(target), contract(definition)
        target_pin = sha256(target_raw).hexdigest()
        source_pin = sha256(definition_raw).hexdigest()
        args = ["--profile", "v1", "--bundle", target, target_pin, "--entry-plan", entry["plan_hash"],
                "--definition", definition, source_pin, "--definition-plan", selected["plan_hash"],
                "--operation", KEY]
        result = json.loads(call("definition-import", *args))
        expect = target_raw + b"\ndef " + KEY.encode() + b" {\n" + definition_raw + b"\n}\n"
        assert result == {"schema": 1, "status": "draft", "formula": expect.decode(),
                          "operation": KEY, "bundle_sha256": target_pin, "source_sha256": source_pin,
                          "entry_plan_sha256": entry["plan_hash"], "definition_plan_sha256": selected["plan_hash"]}
        assert list(work.iterdir()) == []
        assert (target.read_bytes(), definition.read_bytes()) == (target_raw, definition_raw)

        draft = work / "draft.loom"
        draft.write_bytes(expect)
        assert contract(draft) == entry
        portable = json.loads(call("compile-text", draft))
        old = json.loads(call("compile-text", target))
        assert portable["entry"] == old["entry"]
        assert set(portable["definitions"]) == {PREVIOUS, KEY}
        assert portable["definitions"][PREVIOUS] == old["definitions"][PREVIOUS]
        assert portable["definitions"][KEY] == json.loads(call("compile-text", definition))

        for index in (4, 6, 9, 11):
            spoiled = args.copy()
            spoiled[index] = "0" * 64
            call("definition-import", *spoiled, error="conflict")
        collision = args.copy()
        collision[-1] = PREVIOUS
        call("definition-import", *collision, error="conflict")

        nested = work / "nested.loom"
        nested.write_text("loom bundle 1;\nentry {\n" + definition_raw.decode() + "}\n")
        assert contract(nested) == selected
        unsupported = args.copy()
        unsupported[8:10] = [nested, sha256(nested.read_bytes()).hexdigest()]
        call("definition-import", *unsupported, error="policy_denied")

        # Only the test explicitly invokes the prior entry and new operation.
        assert json.loads(call("run-text", draft)) == {"result": {"units": 4}}
        caller_source = draft.read_text()
        old_call = "let capacity=local.capacity@1.0.0();"
        assert caller_source.count(old_call) == 1
        caller = work / "explicit-caller.loom"
        caller.write_text(caller_source.replace(
            old_call, "input proposal:int64;\n  let capacity=local.capacity@2.0.0(units=$inputs.proposal);", 1))
        assert contract(caller)["plan_hash"] != entry["plan_hash"]
        for val in [-(1 << 63), (1 << 63) - 1]:
            sample = work / "test-input.json"
            sample.write_text(json.dumps({"proposal": val}))
            assert json.loads(call("run-text", caller, "--input", sample)) == {"result": {"units": val}}
        assert (target.read_bytes(), definition.read_bytes()) == (target_raw, definition_raw)

        print(f"PASS definition import; entry={entry['plan_hash']} definition={selected['plan_hash']}")


if __name__ == "__main__":
    check(Path(sys.argv[1]).resolve(strict=True))
