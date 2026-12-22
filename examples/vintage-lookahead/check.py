"""Independent hindsight witness for artificial release vintages."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory


HERE = Path(__file__).resolve().parent
PINS = {
    "known.loom": "033d3a1ad59588db2d950e022d3396c9150130be92afada80381a47f2a42c7ba",
    "hindsight.loom": "da71b90496f947e872f0413ff1044f12ad7d330633d971537fdf5c6a4138609e",
    "contract.json": "a194a1cd15df78858aa5eab70ff6c9a81cc051a0c1d379923120a1daf924bda6",
    "development.json": "cf1c71e77c5f5d621498af880713c0a4947d641a54a097da8ba393987dca5008",
    "holdout.json": "2d9412bb2f699b5f39bc4fddc4b494f8454095e3c137c5d341f341e0f07a1bea",
}
PLANS = {
    "known": "ca5ad5a28cb31ebc0da23329118882d0b33c9befff8665cbf543a67cdcaf2bbb",
    "hindsight": "e3dfa5eca90b073ffc542d6a76e190d10dcd642d3bceb32e916739dbb45b83ee",
}
# Independent expected action labels and release times (known, latest).
EXPECTED = {
    "D1": (False, True, 7, 12), "D2": (True, True, 10, 10), "D3": (True, False, 5, 11),
    "H1": (False, True, 22, 30), "H2": (False, False, 28, 28),
}


def file(name):
    path = HERE / name
    assert sha256(path.read_bytes()).hexdigest() == PINS[name]
    return path


def oracle(data):
    decision, = data["decisions"]
    releases = [row for row in data["releases"] if row["sensor"] == decision["sensor"]]
    known = [row for row in releases if row["available"] <= decision["at"]
             and 0 <= decision["at"] - row["observed"] <= 30]
    a = max(known, key=lambda row: (row["observed"], row["available"]))
    b = max(releases, key=lambda row: row["available"])
    return decision, a, b


def check(binary, root):
    def call(*args, deny=None):
        proc = subprocess.run(
            [str(binary), *map(str, args)], cwd=root, env={"HOME":str(root),"PATH":"/usr/bin:/bin"},
            stdin=subprocess.DEVNULL, capture_output=True, timeout=10,
        )
        if deny:
            assert proc.returncode != 0 and not proc.stdout
            assert json.loads(proc.stderr)["code"] == deny
        else:
            assert proc.returncode == 0 and not proc.stderr, proc.stderr
        return proc.stdout

    formulas = {name: file(name+".loom") for name in PLANS}
    for name, formula in formulas.items():
        meta = json.loads(call("contract-text", formula))
        assert meta["plan_hash"] == PLANS[name]
        (root/(name+".json")).write_bytes(call("compile-text", formula))
    development, fresh = file("development.json"), file("holdout.json")
    contract = file("contract.json")
    args = (
        contract, formulas["known"], formulas["hindsight"], development, fresh,
        "--expect-incumbent", PLANS["known"], "--expect-candidate", PLANS["hindsight"],
        "--expect-contract", PINS["contract.json"], "--expect-regression", PINS["development.json"],
        "--expect-fresh", PINS["holdout.json"],
    )
    raw = call("compare-drafts-split", *args)
    checked = (HERE / "report.json").read_bytes()
    assert sha256(checked).hexdigest() == "e974bbbcd0e09802d1a82c9e958a3073e713025f34a99ba30992ebac8dd49e29"
    assert raw == checked
    report = json.loads(raw)

    def scores(split):
        data = report[split]
        return (data["incumbent"]["correct"], data["candidate"]["correct"],
                data["regressions"], data["improvements"])

    assert scores("regression") == (3, 1, 2, 0)
    assert scores("fresh") == (2, 1, 1, 0)
    call("compare-drafts-split", *args[:-1], "0"*64, deny="conflict")

    def run(data, fmt, side):
        sample = root / "sample.json"
        sample.write_text(json.dumps(data), encoding="utf-8")
        if fmt == "text":
            args = ("run-text", formulas[side])
        else:
            args = ("run",root/(side+".json"))
        return json.loads(call(*args,"--input",sample))

    cases = json.loads(development.read_bytes()) + json.loads(fresh.read_bytes())
    assert [case["case_id"] for case in cases] == list(EXPECTED)
    leaked = []
    for case in cases:
        data = case["input"]
        decision, a, b = oracle(data)
        known, hindsight = (row["level"] >= 60 for row in (a,b))
        label = case["case_id"]
        assert (known,hindsight,a["available"],b["available"]) == EXPECTED[label]
        if b["available"] > decision["at"]:
            leaked.append(label)
        for side, expected in (("known",known), ("hindsight",hindsight)):
            want = {"results":[dict(decision,needs_inspection=expected)]}
            if side == "known":
                assert case["expected"] == want
            assert run(data,"text",side) == run(data,"json",side) == want
    assert leaked == ["D1","D3","H1"]
    # Change only D1's later release value, keeping earlier visible data fixed.
    data = cases[0]["input"]
    modified = dict(data, releases=[dict(row,level=20) if row["available"] == 12 else row
                                    for row in data["releases"]])
    assert run(data,"text","known") == run(modified,"text","known")
    assert run(data,"text","hindsight") != run(modified,"text","hindsight")
    for name in PINS:
        file(name)
    print("Decision-time 3/3 development, 2/2 holdout; hindsight 1/3 and 1/2.")
    print("Post-cutoff releases affected D1, D3, H1; D2/H2 boundary revisions are allowed.")


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: python3 -IB check.py TRUSTED_ATOMLOOM")
    with TemporaryDirectory(prefix="atomloom-vintage-lookahead-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True),Path(tmp))
