"""Deterministic exact text/portable check for the sparse paired report."""
from hashlib import sha256
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PINS = {
    "flow.loom": "1ca2bc92f82fac5663ba0536ca7315d59ddece5bc746d9ae0573edd04adb48e3",
    "workspace.json": "f7c11d7ead7ea61da28430e131cace1043447dc7e4ab8b178f74218c71583bc0",
    "input.json": "987e962cd3f1abec5829fe62d5a7a97808b38167a4521bd83def338478f109b4",
    "expected.json": "8acfc2e5cd4179285b2e07d15fe0dd45bac5445b6e1aa09b9eb5abd5c4c9b3f0",
    "oracle.py": "b129ab9d5f149d8e6940ab09fc9a2ccc0a2fc05b1061d76e9dbd9027c30b3515",
    "reversed.json": "dbdcd047cab7669dde845ea522bd68d436e90c69a799e03e7085f63fe21017fd",
    "duplicate.json": "255286a1db4fc368363f4bdb0ae59e75d24e5200d7e2b02542862323f94df22f",
    "off-roster.json": "a95913ec0b450ae858f872a38ccc1136d745230c8c8424ce57c8175156ab61cd",
    "wrong-bool.json": "abfd7c57231fbbac0ac6f3979aeae0746d3b96226e3e0dfedabb6ffe92e2303d",
}


def decode(raw):
    def closed(pairs):
        obj = dict(pairs)
        assert len(obj) == len(pairs), "duplicate JSON member"
        return obj
    return json.loads(raw, object_pairs_hook=closed)


def verify(cli_path, scratch, max64):
    exact = {}
    for name, digest in PINS.items():
        exact[name] = (HERE / name).read_bytes()
        assert sha256(exact[name]).hexdigest() == digest, name
    assert decode(exact["workspace.json"]) == dict(
        format="atomloom.studio.workspace", version=1,
        formula=exact["flow.loom"].decode("utf-8"), inputs=exact["input.json"].decode("utf-8"),
    )
    reference = runpy.run_path(str(HERE / "oracle.py"))["reference"]
    sample, expected = decode(exact["input.json"]), decode(exact["expected.json"])
    assert reference(sample) == expected
    flow = HERE / "flow.loom"
    portable, inputs = scratch / "portable.json", scratch / "inputs.json"

    def cli(*args, denied=False):
        action = subprocess.run([cli_path, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                                capture_output=True, timeout=15)
        if denied:
            assert action.returncode == 1 and not action.stdout, "refusal must have no result"
        else:
            assert action.returncode == 0 and not action.stderr, "native CLI verification failed"
        return action.stdout

    portable.write_bytes(cli("compile-text", flow))

    def check(value, denied=False):
        if denied:
            try:
                reference(value)
            except AssertionError:
                pass
            else:
                raise AssertionError("independent oracle did not reject")
        inputs.write_text(json.dumps(value), encoding="utf-8")
        a = cli("run-text", flow, "--input", inputs, denied=denied)
        b = cli("run", portable, "--input", inputs, denied=denied)
        assert a == b, "text/portable output differs"
        if not denied:
            result = decode(a)
            assert result == reference(value), "native result differs from ordered oracle"
            return result
        return None

    assert check(sample) == expected
    assert check(decode(exact["reversed.json"])) == expected
    reverse_roster = check(dict(sample, roster=sample["roster"][::-1]))
    assert [p["period_key"] for p in reverse_roster["periods"]] == [["P2"], ["P1"]]
    assert check(dict(roster=[], baseline=[], candidate=[])) == dict(cases=[], periods=[])
    assert all(r["coverage"] == "neither" for r in check(dict(sample, baseline=[], candidate=[]))["cases"])
    one_sided = dict(sample, baseline=[sample["baseline"][0]], candidate=[sample["candidate"][1]])
    result = check(one_sided)
    assert all(r["comparison"] == "not_paired" for r in result["cases"])
    assert {r["coverage"] for r in result["cases"]} == {"baseline_only", "candidate_only", "neither"}

    for name in ("duplicate.json", "off-roster.json", "wrong-bool.json"):
        check(decode(exact[name]), denied=True)
    check(dict(sample, roster=[]), denied=True)
    max_roster = [dict(period="P", case_id=f"case{i}") for i in range(65)]
    max_outcomes = [dict(r, correct=False) for r in max_roster]
    check(dict(roster=max_roster, baseline=[], candidate=[]), denied=True)
    check(dict(roster=max_roster[:64], baseline=max_outcomes, candidate=[]), denied=True)
    check(dict(roster=max_roster[:64], baseline=[], candidate=max_outcomes), denied=True)

    # The 64-row cap is a validity ceiling, not a promise the engine's
    # default budget accepts every maximal pairing. Opt in to one sparse
    # boundary witness only when this scenario fits the selected engine.
    if max64:
        assert len(check(dict(roster=max_roster[:64], baseline=[], candidate=[]))["cases"]) == 64


if __name__ == "__main__":
    if len(sys.argv) not in (2, 3) or not Path(sys.argv[1]).is_absolute() or (
        len(sys.argv) == 3 and sys.argv[2] != "--sparse-64"
    ):
        raise SystemExit("usage: check.py /absolute/path/to/atomloom [--sparse-64]")
    with TemporaryDirectory(prefix="atomloom-sparse-paired-") as folder:
        verify(Path(sys.argv[1]), Path(folder), len(sys.argv) == 3)
    print("Sparse paired outcomes: exact text/portable parity and no-output refusals.")
