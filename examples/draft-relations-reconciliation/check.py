"""Independently authored synthetic, exact and negative audit-draft-relations oracle."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile

HERE = Path(__file__).resolve().parent
PINS = {
    "contract.json": "64f0828515e2edae5c0429fb2923c57e8ad200f970234e881f3fece71abad7b1",
    "policy.json": "47471284e50da2fdb246dda5acc3d64686d031484c8b62aef6c163be66e17ba3",
    "roster.json": "3497b16cfce8efc6536dedbae2b50dce6dbad251714e618bbf84bbb1a43f64a5",
    "blind.json": "6d3a62c8c3286eb60050fc9ab52aa0ef366d75eaf7a961af2da2d2f0a891eef9",
    "oracle.json": "86c719470cea29617fda34264bb08dad68d44d7f383987278e478a1861e05cfd",
}

def fields(pairs):
    out = {}
    for k, v in pairs:
        if k in out:
            raise ValueError("duplicate JSON field")
        out[k] = v
    return out

def reject_number(_):
    raise ValueError("noninteger JSON number")

def decode(raw):
    return json.loads(raw.decode("utf-8"), object_pairs_hook=fields,
                      parse_float=reject_number, parse_constant=reject_number)

def wire(v):
    # Use canonically serialized structural equality: False is not the integer 0.
    return json.dumps(v, ensure_ascii=False, sort_keys=True, separators=(",", ":"))

def digest(path):
    return sha256(path.read_bytes()).hexdigest()

def objects(doc):
    if isinstance(doc, dict):
        yield doc
        for v in doc.values():
            yield from objects(v)
    elif isinstance(doc, list):
        for v in doc:
            yield from objects(v)

def command(cli, blind, overrides=None, policy=None, roster=None):
    policy = policy or HERE / "policy.json"
    roster = roster or HERE / "roster.json"
    args = [str(HERE / "contract.json"), str(policy), digest(policy),
            str(roster), digest(roster), str(blind), digest(blind)]
    for i, value in (overrides or {}).items():
        args[i] = value
    return subprocess.run([cli, "audit-draft-relations", *args],
                          cwd=blind.parent, capture_output=True, timeout=15)

def exact_report(patterns, native_calls=None):
    count = len(patterns[0])
    rows = []
    for i, pattern in enumerate(patterns, 1):
        assert len(pattern) == count
        row = dict(candidate=i, passed=pattern.count("pass"), mismatch=pattern.count("mismatch"),
                   incomplete=pattern.count("incomplete"),
                   results=[dict(pair=j, status=state) for j, state in enumerate(pattern, 1)])
        if native_calls is not None:
            row["native_calls"] = native_calls[i - 1]
        rows.append(row)
    return dict(schema=1, status="blind_relations", pairs=count,
                comparable=native_calls is not None, candidates=rows)

def main():
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /path/to/built/atomloom")
    binary = Path(sys.argv[1]).resolve(strict=True)
    if not binary.is_file():
        raise SystemExit("expected a built AtomLoom binary")
    for name, pin in PINS.items():
        assert digest(HERE / name) == pin, f"fixture drift: {name}"
    blind = HERE / "blind.json"
    original = decode(blind.read_bytes())
    oracle = decode((HERE / "oracle.json").read_bytes())
    # The first candidate is anchored to the handwritten source/variant counts.
    ref = [r["outcome"] for r in oracle["ordinals"]]
    assert ref == ["pass"] * 7 + ["incomplete"]
    assert oracle["overall"] == {"pass":7,"mismatch":0,"incomplete":1}
    patterns = [
        ref,
        ["pass"] * 4 + ["mismatch", "pass", "pass", "incomplete"],
        ["pass"] * 5 + ["mismatch", "mismatch", "pass"],
        ["pass"] * 5 + ["mismatch", "mismatch", "pass"],
    ]
    markers = {
        value for item in objects(original) for k, value in item.items()
        if k in ("id", "case_id", "family", "relation_id") and isinstance(value, str)
    }
    markers.update({"no identity field", "INVALID_PIN_TEST", "duplicate-normalized-owned",
                    "reversed-owned", "reuse-side-owned", "fresh-invisible-label",
                    "keyed_remaining", "full_change_count", "constant_remaining", "ordered_remaining",
                    "remaining", "private_case_extra", str(HERE), str(binary), *PINS.values()})
    # Boundaries prevent a random digest substring from counting as a disclosure.
    def redacted(payload):
        for marker in markers:
            assert marker.encode("utf-8") not in payload, "raw fixture/pin/plan leaked"

    checked = command(binary, blind)
    assert checked.returncode == 0 and not checked.stderr, checked.stderr
    redacted(checked.stdout)
    assert wire(decode(checked.stdout)) == wire(exact_report(patterns))
    for _ in range(2):
        repeat = command(binary, blind)
        assert repeat.returncode == 0 and not repeat.stderr and repeat.stdout == checked.stdout

    def rejected(file, code, override=None):
        result = command(binary, file, override)
        assert result.returncode == 1 and not result.stdout
        redacted(result.stderr)
        # No diagnostics, transient paths, atom failures, or extra status fields.
        assert wire(decode(result.stderr)) == wire(
            dict(code=code, stage="atom", message="operation rejected"))

    for i in (2, 4, 6):
        rejected(blind, "conflict", {i: "0" * 64})
    rejected(blind, "invalid_input", {6: "INVALID_PIN_TEST"})

    with tempfile.TemporaryDirectory(prefix="al08-relations-check-") as tmp:
        root = Path(tmp)
        def save(name, payload):
            path = root / name
            path.write_text(wire(payload), encoding="utf-8")
            return path

        # This is deliberately a derivative of the same seven complete pairs,
        # not further independent validation data and not a ranking.
        complete = save("complete.json", original[:7])
        done = command(binary, complete)
        assert done.returncode == 0 and not done.stderr, done.stderr
        redacted(done.stdout)
        assert wire(decode(done.stdout)) == wire(exact_report([p[:7] for p in patterns], [28, 28, 0, 42]))

        x = original[0]
        duplicate = dict(x, case_id="duplicate-normalized-owned")
        duplicate["base"] = dict(reversed(list(x["base"].items())))
        duplicate["variant"] = dict(reversed(list(x["variant"].items())))
        # Noncanonical serialized field order must reach normalizing CLI intact.
        dup_file = root / "duplicate.json"
        dup_file.write_text(json.dumps(original + [duplicate], ensure_ascii=False), encoding="utf-8")
        rejected(dup_file, "conflict")
        reversed_pair = dict(x, case_id="reversed-owned", base=x["variant"], variant=x["base"])
        rejected(save("reversed.json", original + [reversed_pair]), "conflict")
        one_side = dict(original[1], case_id="reuse-side-owned", base=x["variant"],
                        variant={"key":"id", "before":[], "after":[{"id":"fresh-invisible-label"}]})
        rejected(save("reuse.json", original + [one_side]), "conflict")
        invalid = dict(original[-1], variant=dict(original[-1]["variant"], after=[4]))
        rejected(save("typed.json", original[:-1] + [invalid]), "invalid_input")
        extra = dict(original[-1], private_case_extra=True)
        rejected(save("extra.json", original[:-1] + [extra]), "invalid_input")
    print("Blind draft relation audit: 8 exact pairs; incomplete run suppresses counters; "
          "7-pair derivative has exact counters without rankings; 9 negative gates passed.")

if __name__ == "__main__":
    main()
