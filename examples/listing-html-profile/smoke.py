"""A reviewed static HTML profile, not a network connector."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli=Path(sys.argv[1]).resolve(strict=True)
home=Path(__file__).resolve().parent
prior=home.parent/"listings-html-workflow"
profile=home/"profile.json"
pin=sha256(profile.read_bytes()).hexdigest()


def run(*args, reject=None):
    p=subprocess.run([cli,*args],capture_output=True,timeout=18)
    if reject:
        assert p.returncode==1 and not p.stdout, p
        assert json.loads(p.stderr)["code"]==reject, p.stderr
        return None
    assert p.returncode==0 and not p.stderr, p.stderr
    return json.loads(p.stdout)


args=("listing-html-profile",profile,pin,"--scope")
review=run(*args,"Киров, продажа")
assert review["status"]=="review_candidate" and review["coverage"]=="partial_only"
assert review["profile_sha256"]==pin and review["scope"]=="Киров, продажа"
assert set(review["inputs"])=={"html","previous","captured_at"}
assert run(*args,"Киров, аренда")["plan_sha256"]!=review["plan_sha256"]
run("listing-html-profile",profile,"0"*64,"--scope","Киров, продажа",reject="conflict")
run(*args,"Другой регион",reject="policy_denied")

with tempfile.TemporaryDirectory(prefix="atomloom-listing-profile-") as tmp:
    root=Path(tmp)
    f= root/"profile.loom"
    f.write_text(review["formula"],encoding="utf-8")
    source=json.loads((prior/"input.json").read_bytes())
    minimal={k:source[k] for k in ("html","previous","captured_at")}
    inp=root/"input.json"
    inp.write_text(json.dumps(minimal,ensure_ascii=False),encoding="utf-8")
    result=run("run-text",f,"--input",inp)
    assert result==json.loads((prior/"expected.json").read_bytes())
    minimal["complete"]=True
    inp.write_text(json.dumps(minimal,ensure_ascii=False),encoding="utf-8")
    run("run-text",f,"--input",inp,reject="invalid_input")

print("Saved HTML profile: exact region choice, approved static selectors, manual preview only, partial coverage cannot be overridden.")
