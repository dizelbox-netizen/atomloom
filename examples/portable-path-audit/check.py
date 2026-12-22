import itertools
import json
from pathlib import Path
import subprocess
import sys
import tempfile

D = Path(__file__).resolve().parent


def audit(rows, limit):
    witnesses = []
    counts = dict(duplicate_pairs=0, case_alias_pairs=0, file_ancestor_pairs=0)
    prefix = lambda a, b: b.startswith(a + "/")
    for j, right in enumerate(rows):
        b = right["path"]
        bf = b.lower()
        for i, left in enumerate(rows[:j]):
            a = left["path"]
            af = a.lower()
            def prefset(s):
                parts = s.split("/")
                return {"/".join(parts[:t]).lower(): "/".join(parts[:t]) for t in range(1, len(parts) + 1)}
            pa, pb = prefset(a), prefset(b)
            case_alias = any(pa[key] != pb[key] for key in pa.keys() & pb.keys())
            checks = (
                ("duplicate_pairs", "duplicate_path", a == b),
                ("case_alias_pairs", "case_alias", bool(case_alias)),
                ("file_ancestor_pairs", "file_ancestor",
                 (left["kind"] == "file" and prefix(af, bf))
                 or (right["kind"] == "file" and prefix(bf, af))),
            )
            for counter, status, active in checks:
                if active:
                    counts[counter] += 1
                    if len(witnesses) < limit:
                        witnesses.append(dict(first=i + 1, second=j + 1, status=status))
    return dict(entries=len(rows), **counts, truncated=sum(counts.values()) > limit, witnesses=witnesses)


def reference(data):
    return {k + "_review": audit(data[k], data["witness_limit"]) for k in ("before", "after")}


def main():
    flow = D / "flow.loom"
    raw = (D / "input.json").read_bytes()
    fixture = json.loads(raw)
    workspace = json.loads((D / "workspace.json").read_bytes())
    assert workspace["formula"].encode() == flow.read_bytes() and workspace["inputs"].encode() == raw
    assert reference(fixture) == json.loads((D / "expected.json").read_bytes())
    row = lambda path, kind="file": dict(path=path, kind=kind)
    dense = dict(fixture, before=[row("X") for _ in range(256)], witness_limit=64)
    positives = [fixture, dict(fixture,before=fixture["before"][::-1], witness_limit=64),
                 dict(fixture, witness_limit=0), dict(fixture,before=[],after=[]), dense]
    # Each two-row pair is probed in both orders, with unrelated parent, implicit
    # shared prefix, explicit directory/file, exact duplicate and same folded leaf.
    shapes = [row("a"), row("A"), row("a","directory"), row("a/C"), row("A/c"),
              row("a/x"), row("b/A")]
    positives.extend(dict(fixture,before=[a,b],after=[b,a])
                     for a,b in itertools.combinations_with_replacement(shapes,2))
    negatives = [dict(fixture,before=[*fixture["before"],row(x)]) for x in
                 ("/a","a/","a/../x","aux.csv","C:x","a\\b","a.","é","a//b","x"*65)]
    negatives.extend((dict(fixture,witness_limit=x) for x in (-1,65,False)))
    negatives.extend((dict(fixture,before=dense["before"]+[row("Y")]),
                      dict(fixture,after=[row("Z","symlink")]),
                      dict(fixture,after=[dict(row("Z"),extra=1)])))
    assert reference(dense)["before_review"]["duplicate_pairs"] == 32640
    assert len(reference(dense)["before_review"]["witnesses"]) == 64
    if sys.argv[1:] == ["--oracle-only"]:
        for case in positives:
            reference(case)
        print("Independent oracle and handwritten golden agree; dense count and cap verified.")
        return
    binary = Path(sys.argv[1])
    assert binary.is_absolute()
    def call(*argv):
        return subprocess.run([binary, *argv], stdin=subprocess.DEVNULL, capture_output=True, timeout=15)
    with tempfile.TemporaryDirectory() as tmp:
        p, data = Path(tmp) / "plan.json", Path(tmp) / "input.json"
        c = call("compile-text", flow)
        assert c.returncode == 0 and c.stdout, c.stderr
        p.write_bytes(c.stdout)
        for accepted, cases in ((True, positives), (False, negatives)):
            for case in cases:
                data.write_text(json.dumps(case), encoding="utf8")
                a, b = call("run-text", flow, "--input", data), call("run", p, "--input", data)
                if accepted:
                    assert a.returncode == b.returncode == 0, (a.stderr,b.stderr)
                    assert a.stdout == b.stdout and json.loads(a.stdout) == reference(case)
                else:
                    assert a.returncode == b.returncode == 1 and not a.stdout and not b.stdout
    print(f"Portable name audit: {len(positives)} exact cases, {len(negatives)} no-output refusals, authored and portable.")


if __name__ == "__main__":
    main()
