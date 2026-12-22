"""Independent checks for exact compile-only handoff between three explicit runs."""
from pathlib import Path
from tempfile import TemporaryDirectory
import hashlib
import json
import subprocess
import sys

FLOW = """loom bundle 1;
def local.not_excluded@1.0.0 {
  loom 1;
  formula not_excluded;
  input item: object;
  input excluded_id: int64;
  let id = object.get_int64@1.0.0(object=$inputs.item,field="id");
  let excluded = logic.equal_int64@1.0.0(a=$steps.id,b=$inputs.excluded_id);
  let keep = logic.not@1.0.0(a=$steps.excluded);
  output keep = $steps.keep;
}
entry {
  loom 1;
  formula snapshot_handoff;
  input previous: records;
  input observed: records;
  input excluded_id: int64;
  let combined = records.concat@1.0.0(rows=$inputs.observed,more=$inputs.previous);
  let unique = records.unique_by@1.0.0(rows=$steps.combined,key="id",policy="first");
  filter kept then local.not_excluded@1.0.0(items=$steps.unique,excluded_id=$inputs.excluded_id);
  output registry = $steps.kept;
  output observed = $inputs.observed;
}
""".replace("\n", "\r\n")

def exact(pairs):
    result = {}
    for k, v in pairs:
        if k in result:
            raise ValueError("duplicate key")
        result[k] = v
    return result

def decode(raw):
    return json.loads(raw, object_pairs_hook=exact)

def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()

def run(binary, root, args, code=None):
    p = subprocess.run([binary, *args], cwd=root, capture_output=True, timeout=10)
    if code is not None:
        assert p.returncode != 0 and not p.stdout and decode(p.stderr)["code"] == code, args[0]
        return
    assert p.returncode == 0 and not p.stderr, p.stderr
    return p.stdout

def prove(binary, oracle, root):
    fixture = decode((oracle / "fixtures.json").read_bytes())
    def dump(name, data):
        p = root / name
        p.write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")
        return p
    def workspace(name, obs, dropped):
        return dump(name, {"format":"atomloom.studio.workspace","version":1,
                    "formula":FLOW,"inputs":json.dumps({"previous":[],"observed":obs,"excluded_id":dropped})})
    a = workspace("a.json", fixture["A-B"]["prior"], 0)
    b = workspace("b.json", fixture["A-B"]["observed"], 9223372036854775807)
    c = workspace("c.json", fixture["B-C"]["observed"], 0)
    contract = decode(run(binary, root, ["check-workspace", b, "--expect-workspace", digest(b)]))
    plan = contract["plan_hash"]
    assert contract["input_schema"]["properties"]["previous"] == {"type":"array","items":{"type":"object"}}
    assert contract["output_schema"]["properties"]["registry"] == {"type":"array","items":{"type":"object"}}
    decl = dump("decl.json", {"registry":"records"})

    def execute(p, dest):
        result = root / dest
        result.write_bytes(run(binary, root, ["run-workspace", p, "--expect-plan", plan, "--expect-workspace", digest(p)]))
        return result
    def carry(case, before, result):
        before_bytes = before.read_bytes()
        result_bytes = result.read_bytes()
        cmd = ["workspace-next", before, "--expect-workspace", digest(before),
               "--expect-plan", plan, "--result", result, "--expect-result", digest(result),
               "--output", "registry", "--input", "previous"]
        prior_listing = set(root.iterdir())
        payload = run(binary, root, cmd)
        assert set(root.iterdir()) == prior_listing
        assert before.read_bytes() == before_bytes and result.read_bytes() == result_bytes
        received = root / (case + ".workspace.json")
        received.write_bytes(payload)
        def normalized(path):
            d = decode(path.read_bytes())
            d["inputs"] = decode(d["inputs"])
            d["input_type"] = "records"
            assert d["formula"] == FLOW
            return d
        norm_before = dump(case + ".before.check.json", normalized(before))
        norm_after = dump(case + ".after.check.json", normalized(received))
        subprocess.run([sys.executable, "-I", "-B", oracle/"check.py", case,
                        norm_before, norm_after, "/inputs/previous", "/inputs/observed",
                        decl, "/registry", "/input_type"], cwd=root, check=True, timeout=10)
        return received, cmd
    result = execute(a, "a.out.json")
    assert decode(result.read_bytes())["registry"] == fixture["A-B"]["prior"]
    carried, args = carry("A-B", b, result)
    second = execute(carried, "b.out.json")
    assert decode(second.read_bytes())["registry"] == fixture["B-C"]["prior"]
    carried, _ = carry("B-C", c, second)
    third = execute(carried, "c.out.json")
    assert decode(third.read_bytes()) == {"registry":fixture["B-C"]["prior"],"observed":[]}
    for index in (3, 5, 9):
        wrong = list(args)
        wrong[index] = "0"*64
        run(binary, root, wrong, "conflict")
    tampered = dump("extra.json", {**decode(result.read_bytes()),"not_declared":[]})
    wrong = list(args)
    wrong[7], wrong[9] = tampered, digest(tampered)
    run(binary, root, wrong, "invalid_input")
    print("Three explicit runs; two compile-only handoffs; exact signed limits and no implicit write.")

if __name__ == "__main__":
    with TemporaryDirectory(prefix="atomloom-workspace-next-e2e-") as d:
        prove(Path(sys.argv[1]).resolve(strict=True), Path(sys.argv[2]).resolve(strict=True), Path(d))
