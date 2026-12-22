from pathlib import Path
import itertools
import json
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent

def oracle(rows):
    # Independent per-source linear search, no graph map or cached results.
    def equal(a, b):
        return type(a) is type(b) and a == b

    def key(v):
        return (type(v) is int and -(2**63) <= v < 2**63) or (
            type(v) is str and 0 < len(v.encode()) <= 128)

    def walk(start):
        seen = []
        current = start
        while True:
            matches = [row["to"] for row in rows if equal(row["from"], current)]
            if not matches:
                return {"from": start, "to": current, "hops": len(seen)}
            if len(matches) != 1 or any(equal(current, old) for old in seen):
                raise ValueError("ambiguous or cyclic")
            seen.append(current)
            current = matches[0]

    if len(rows) > 512 or not all(set(row) == {"from", "to"} and key(row["from"])
                                   and key(row["to"]) for row in rows):
        raise ValueError("bad rows")
    return {"resolved": [walk(row["from"]) for row in rows]}

def pair(a, b):
    return {"from": a, "to": b}

def check(binary):
    flow = HERE / "flow.loom"
    rows = json.loads((HERE / "input.json").read_bytes())["aliases"]
    golden = json.loads((HERE / "expected.json").read_bytes())
    assert oracle(rows) == golden
    workspace = json.loads((HERE / "workspace.json").read_bytes())
    assert workspace["formula"].encode() == flow.read_bytes()
    assert workspace["inputs"].encode() == (HERE / "input.json").read_bytes()

    def cli(args):
        return subprocess.run([binary, *map(str,args)], stdin=subprocess.DEVNULL, capture_output=True,
                              check=False, timeout=15)

    with tempfile.TemporaryDirectory(prefix="atomloom-alias-check-") as td:
        portable = Path(td) / "flow.json"
        compiled = cli(["compile-text", flow])
        assert compiled.returncode == 0 and compiled.stdout, compiled.stderr
        portable.write_bytes(compiled.stdout)

        def run(data, expected=None):
            inp = Path(td) / "input.json"
            inp.write_text(json.dumps({"aliases": data}), encoding="utf8")
            a = cli(["run-text", flow, "--input", inp])
            b = cli(["run", portable, "--input", inp])
            if expected is None:
                assert all(p.returncode and not p.stdout for p in (a,b))
            else:
                assert a.returncode == b.returncode == 0, (a.stderr,b.stderr)
                assert a.stdout == b.stdout
                assert json.loads(a.stdout) == expected

        for data in (rows, rows[::-1], [], [pair("7",7), pair(7,"terminal")],
                     [pair("x"*128,"é"*64)]):
            run(data, oracle(data))
        chain = [pair(i,i+1) for i in range(512)]
        run(chain, {"resolved":[{"from":i,"to":512,"hops":512-i} for i in range(512)]})
        for tail in ([pair("x","x")], [pair("x","y"),pair("y","x")],
                     [rows[0]], [pair("0007","different")], [pair(True,"x")],
                     [pair("x",None)], [pair("x","")], [pair("x","é"*65)],
                     [{"from":"x","to":"y","extra":0}]):
            run(rows+tail)
        run(chain+[pair(512,513)])

if __name__ == "__main__":
    if sys.argv[1:] == ["--oracle-only"]:
        data = json.loads((HERE/"input.json").read_bytes())["aliases"]
        assert oracle(data) == json.loads((HERE/"expected.json").read_bytes())
        keys = (0, "0", "x")
        accepted=refused=0
        for targets in itertools.product((*keys,"terminal",None),repeat=3):
            rows = [pair(key,to) for key,to in zip(keys,targets) if to is not None]
            try:
                outcome = oracle(rows)
            except ValueError:
                refused += 1
            else:
                accepted += 1
                assert [row["from"] for row in outcome["resolved"]] == [row["from"] for row in rows]
        assert accepted and refused and accepted+refused==125
        print(f"Handwritten fixture matched; independent oracle classified {accepted} acyclic and {refused} cyclic tables.")
    else:
        assert len(sys.argv)==2 and Path(sys.argv[1]).is_absolute()
        check(sys.argv[1])
        print("Alias chains: 6 exact positives and 10 no-output refusals, text and portable.")
