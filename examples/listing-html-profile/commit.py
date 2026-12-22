"""Commit one verified authored HTML profile without trusting sales or coverage."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli=Path(sys.argv[1]).resolve(strict=True)
fx=Path(__file__).resolve().parent
inputs=json.loads((fx.parent/"listings-html-workflow"/"input.json").read_bytes())
expected=json.loads((fx.parent/"listings-html-workflow"/"expected.json").read_bytes())["report"]


def digest(path):
    return sha256(path.read_bytes()).hexdigest()


def write(path,value):
    path.write_text(json.dumps(value,ensure_ascii=False),encoding="utf-8")


def call(*args,reject=None):
    p=subprocess.run([cli,*args],capture_output=True,timeout=20)
    if reject:
        assert p.returncode==1 and not p.stdout,p
        assert json.loads(p.stderr)["code"]==reject,p.stderr
        return None
    assert p.returncode==0 and not p.stderr,p.stderr
    return json.loads(p.stdout)


with tempfile.TemporaryDirectory(prefix="atomloom-html-import-") as tmp:
    root=Path(tmp)
    store=root/"registry"
    profile=fx/"profile.json"
    review=call("listing-html-profile",profile,digest(profile),"--scope",inputs["scope"])
    formulafile=root/"reviewed.json"
    formulafile.write_text(review["canonical"],encoding="utf-8")
    assert call("validate",formulafile)["hash"]==review["plan_sha256"]
    pack=root/"selected.pack.json"
    operation="local.listing.html@1.0.0"
    call("pack-wrap",formulafile,"--id","local.listing@1.0.0","--operation",operation,
         "--expect-plan",review["plan_sha256"],"--out",pack)

    def invoke(request,*,plan=review["plan_sha256"],reject=None):
        return call("property-import","--store",store,"--html-workflow",pack,digest(pack),"--operation",operation,
                    "--expect-plan",plan,"--input",request,reject=reject)

    first=root/"trusted-before.json"
    previous=inputs["previous"]
    write(first,dict(previous,complete=True,listings=[
        {k:r[k] for k in ("external_id","title","status","price")} for r in previous["listings"]]))
    assert call("property-import","--store",store,"--scan",first)["state"]==previous

    request=root/"capture.json"
    write(request,{"html":inputs["html"],"captured_at":inputs["captured_at"]})
    before=(store/"state.json").read_bytes()
    invoke(request,plan="0"*64,reject="conflict")
    assert (store/"state.json").read_bytes()==before
    updated=invoke(request)
    assert updated["state"]==expected["state"] and updated["events"]==expected["events"]
    meta=updated["run"]
    assert meta["plan_sha256"]==review["plan_sha256"] and meta["pack_sha256"]==digest(pack)
    assert meta["input_sha256"]==digest(request) and meta["html_profile"]=={"currency":"RUB","minor_digits":2}
    state=call("property-status","--store",store)
    assert state["state"]==expected["state"] and state["history"][-1]["run"]==meta

    stable=(store/"state.json").read_bytes()
    # Late partial evidence cannot roll back a price; exact replay cannot add
    # history or mark the card outside this capture as missing.
    delayed=root/"delayed.json"
    write(delayed,{"html":inputs["html"].replace("5100000.25","5200000.25"),
                   "captured_at":inputs["captured_at"]-5})
    invoke(delayed,reject="conflict")
    invoke(request,reject="conflict")
    assert (store/"state.json").read_bytes()==stable
    assert call("property-status","--store",store)==state

    write(request,{"html":inputs["html"].replace('data-state="active"','data-state="sold_confirmed"',1),"captured_at":300})
    invoke(request,reject="policy_denied")
    write(request,{"html":"<main></main>","captured_at":300})
    invoke(request,reject="source_unavailable")
    write(request,{"html":inputs["html"],"captured_at":300,"complete":True})
    invoke(request,reject="invalid_input")
    assert (store/"state.json").read_bytes()==stable

print("Authored HTML registry: selected profile commits once, keeps unseen active, rejects late/replayed observations, forged sale, empty and coverage override.")
