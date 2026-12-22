"""Offline checks for the bounded effective-dated version recipe."""
from hashlib import sha256
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PINS = {
    "flow.loom": "0ecdbfa42475f835a632647858d780ce6e50ebfd83103d746d96cd4c1bd7ddd4",
    "workspace.json": "9017e3c58320047ed3d39bb672be61f83cae77764d0b35e6fad890adb37744ea",
    "input.json": "584399e764423b6e1307d5b2f0106e2bb2448a202ee912a88f5bcbef64788d8e",
    "expected.json": "c706037bfaefdb94a7ac04d6e8fa12276dc8927478305dfed967f36f696d272d",
    "oracle.py": "e045fe328e5ce74ab78175ac5e21d8230e9c249c60373240bf897f27dcc01209",
    "duplicate.json": "ff00fb35cc0d70a1507b03956c7dfd04de1a4b49c7fac4d11d57de990afe42d2",
    "invalid-end.json": "d16af3cc26ccbfda173ba293aabddf77e95f1accaa08f178fedc82aaf2f85ad5",
    "malformed.json": "89aee2e94cc131f2ab1bacdc58ee57429ecb3ac8c4d3877647db99dd56414c62",
    "overlap.json": "5b70858c0dba3ab7ded7a292454ae866ddb8b86b95efff5b2f957636d0162955",
}


def decode(raw):
    def closed(pairs):
        obj = dict(pairs)
        assert len(obj) == len(pairs), "duplicate JSON member"
        return obj
    return json.loads(raw, object_pairs_hook=closed)


def verify(cli_path, scratch):
    exact = {}
    for name, digest in PINS.items():
        exact[name] = (HERE / name).read_bytes()
        assert sha256(exact[name]).hexdigest() == digest, name
    assert decode(exact["workspace.json"]) == dict(
        format="atomloom.studio.workspace", version=1,
        formula=exact["flow.loom"].decode("utf-8"), inputs=exact["input.json"].decode("utf-8"),
    )
    reference = runpy.run_path(str(HERE / "oracle.py"))["reference"]
    sample = decode(exact["input.json"])
    expected = decode(exact["expected.json"])
    assert reference(sample) == expected and len(expected["review"]) == 9
    flow = HERE / "flow.loom"
    portable, inputs = scratch / "portable.json", scratch / "inputs.json"

    def cli(*args, denied=False):
        p = subprocess.run([cli_path, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                           capture_output=True, timeout=15)
        if denied:
            assert p.returncode == 1 and not p.stdout, "refusal must have no output"
        else:
            assert p.returncode == 0 and not p.stderr, "native CLI verification failed"
        return p.stdout

    portable.write_bytes(cli("compile-text", flow))

    def check(value, denied=False):
        if denied:
            try:
                reference(value)
            except AssertionError:
                pass
            else:
                raise AssertionError("bad case not rejected by the independent oracle")
        inputs.write_text(json.dumps(value, ensure_ascii=False), encoding="utf-8")
        a = cli("run-text", flow, "--input", inputs, denied=denied)
        b = cli("run", portable, "--input", inputs, denied=denied)
        assert a == b, "text/portable bytes differ"
        if not denied:
            result = decode(a)
            assert result == reference(value), "native result differs from ordered oracle"
            return result
        return None

    assert check(sample) == expected
    assert check(dict(sample, versions=sample["versions"][::-1])) == expected
    assert check(dict(sample, points=[])) == {"review": []}
    assert all(not r["matches"] for r in check(dict(sample, versions=[]))["review"])
    assert check({"points": [], "versions": []}) == {"review": []}

    for n in ("duplicate.json", "invalid-end.json", "malformed.json", "overlap.json"):
        check(decode(exact[n]), denied=True)
    check(dict(decode(exact["overlap.json"]), points=[]), denied=True)
    point, version = sample["points"][0], sample["versions"][0]
    check(dict(sample, points=[dict(point, id="unsafe id"), *sample["points"][1:]]), denied=True)
    check(dict(sample, versions=[dict(version, id="a"*65), *sample["versions"][1:]]), denied=True)
    check(dict(sample, versions=[dict(version, label="я"*65), *sample["versions"][1:]]), denied=True)
    check(dict(sample, points=[dict(point, id=f"q{i}") for i in range(17)]), denied=True)
    check(dict(sample, versions=[dict(version, id=f"v{i}", key=f"K{i}") for i in range(33)]), denied=True)


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-effective-versions-") as folder:
        verify(Path(sys.argv[1]), Path(folder))
    print("Effective versions: exact text/portable parity and no-output refusals.")
