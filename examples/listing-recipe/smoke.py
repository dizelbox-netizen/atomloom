"""Review a domain column mapping, then explicitly preview its formula."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fx = Path(__file__).resolve().parent


def call(*args, reject=None):
    r = subprocess.run([cli, *args], capture_output=True, timeout=20)
    if reject:
        assert r.returncode == 1 and not r.stdout, r
        error=json.loads(r.stderr)
        assert error["code"]==reject, error
        return None
    assert r.returncode == 0 and not r.stderr, r.stderr
    return json.loads(r.stdout)


review=call("listing-recipe",fx/"recipe.json")
assert review["status"]=="review_candidate" and review["mode"]=="local_preview_only" and review["coverage"]=="partial_only"
assert {"field":"price_minor","source_column":"Цена коп.","kind":"int64"} in review["fields"]
assert "complete" not in review["inputs"]

with tempfile.TemporaryDirectory(prefix="atomloom-recipe-") as tmp:
    root=Path(tmp)
    text, formula=root/"reviewed.loom", root/"reviewed.json"
    text.write_text(review["formula"],encoding="utf-8")
    formula.write_text(review["canonical"],encoding="utf-8")
    assert call("validate",formula)["hash"]==review["plan_sha256"]
    preview=call("run-text",text,"--input",fx/"input.json")
    assert call("run",formula,"--input",fx/"input.json")==preview
    state=preview["report"]["state"]
    assert [r["external_id"] for r in state["listings"]]==["A","B","C"]
    assert state["listings"][0]["price"]["minor"]==(1<<63)-1
    assert state["listings"][1]["status"]=="active"
    assert preview["report"]["events"]==[{"external_id":"A","kind":"changed"},{"external_id":"C","kind":"new"}]

    original=json.loads((fx/"recipe.json").read_bytes())
    original["mapping"]["price_minor"]=original["mapping"]["title"]
    bad=root/"duplicate.json"
    bad.write_text(json.dumps(original),encoding="utf-8")
    call("listing-recipe",bad,reject="invalid_input")

print("Listing recipe: localized column mapping, no authoring execution; manual preview preserves exact value and incomplete coverage.")
