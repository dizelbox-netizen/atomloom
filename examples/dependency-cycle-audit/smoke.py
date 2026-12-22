"""Find cyclic groups in a synthetic graph, never schedule anything."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fixture = Path(__file__).resolve().parent
given = json.loads((fixture / "input.json").read_bytes())
with tempfile.TemporaryDirectory(prefix="atomloom-cycle-audit-") as tmp:
    work = Path(tmp)
    user_input = work / "input.json"
    strict_dag = work / "strict-dag.json"

    def run(formula, value, reject=None):
        user_input.write_text(json.dumps(value), encoding="utf-8")
        r = subprocess.run([cli, "run", formula, "--input", user_input],
                           capture_output=True, timeout=15)
        if reject:
            assert r.returncode == 1 and not r.stdout
            assert json.loads(r.stderr)["code"] == reject
            return
        assert r.returncode == 0 and not r.stderr
        return json.loads(r.stdout)

    formula = fixture / "flow.loom.json"
    goal = json.loads(formula.read_bytes())
    goal["steps"] = goal["steps"][:1]
    goal["outputs"].pop("impact")
    goal["steps"][0]["use"] = "graph.ready_batches@1.0.0"
    strict_dag.write_text(json.dumps(goal), encoding="utf-8")
    # The scheduling calculation is invalid with a cycle, but the diagnostic
    # formula explains precisely which groups prevent an acyclic plan.
    run(strict_dag, given, reject="invalid_input")
    expected = json.loads((fixture / "expected.json").read_bytes())
    assert run(formula, given) == expected
    assert run(formula, dict(nodes=given["nodes"][::-1], edges=given["edges"][::-1])) == expected
    bad = given["edges"] + [{"from": "B", "to": "missing"}]
    run(formula, dict(given, edges=bad), reject="invalid_input")
print("Cycle audit: DAG plan rejected; exact 2-node cycle, self-loop, downstream blockage and upstream unaffected nodes reported separately.")
