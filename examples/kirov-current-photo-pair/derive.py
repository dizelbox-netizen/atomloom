import base64
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile

HERE=Path(__file__).resolve().parent
AUTHOR_PIN="c715b52510e15667849a3be42d2e3a5e0bb7a4ee5592b445257090e89abf1fcc"
PLAN_PIN="6d9bca8e74ee298f9ed758b95e8421a34ac90e58da941621d1627b221ade919b"
INHERITED=("m2_card","mir_card","batch_check_metadata","batch_m2","batch_mir","batch_reject","batch_parse_item")

def derive(author):
    raw=Path(author).read_bytes()
    if hashlib.sha256(raw).hexdigest()!=AUTHOR_PIN:
        raise ValueError("Saved-card definitions changed; review inheritance before regenerating.")
    text=raw.decode("utf-8")
    definitions={}
    boundaries=list(re.finditer(r"(?m)^(?:def local\.([a-z0-9_]+)@1\.0\.0 \{|entry \{)",text))
    assert boundaries and boundaries[-1].group(1) is None
    for i,start in enumerate(boundaries[:-1]):
        name=start.group(1)
        assert name and name not in definitions
        definitions[name]=text[start.start():boundaries[i+1].start()].rstrip()
    blocks=[definitions[n] for n in INHERITED]
    own=(HERE/"review.loom.inc").read_text()
    internal="\n".join(blocks+[own])
    assert set(re.findall(r"local\.([a-z0-9_]+)@1\.0\.0",internal)) == set(INHERITED)|{"current_cards_for_explicit_photo_pair"}
    return "loom bundle 1;\n\n"+"\n\n".join(blocks)+"\n\n"+own

def samples():
    base=json.loads((HERE/"capture.json").read_text())
    color=(HERE/"synthetic-color.jpg").read_bytes()
    gray=(HERE/"synthetic-gray.jpg").read_bytes()
    assert color[:2]==bytes.fromhex("ffd8")
    comment=color[:2]+bytes.fromhex("fffe0005")+b"AL!"+color[2:]
    b64=lambda raw:base64.b64encode(raw).decode("ascii")
    same=dict(base,m2_jpeg=b64(color),mir_jpeg=b64(color))
    return {
     "same":same,"other":dict(same,mir_jpeg=b64(gray)),"comment":dict(same,mir_jpeg=b64(comment)),
     "absent":dict(same,cards=base["cards"][:1]),
     "duplicate":dict(same,cards=base["cards"]+[base["cards"][1]]),
     "bare_id":dict(same,m2_id=base["m2_id"].split(":")[1]),
     "bad_jpeg":dict(same,mir_jpeg=b64(color+b"x")),
     "wrong_source":dict(same,mir_id=base["m2_id"]),
    }

def json_text(value):
    return json.dumps(value,ensure_ascii=False,indent=2)+"\n"

def emit_directory(target, files):
    target=Path(target)
    if target.name in ("", ".", ".."):
        raise ValueError("Choose a new output directory.")
    # The output directory and files are exclusively new. Hold directory
    # descriptors so subsequent writes cannot follow a substituted symlink.
    parent=os.open(target.parent,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW)
    try:
        os.mkdir(target.name,0o700,dir_fd=parent)
        out=os.open(target.name,os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW,dir_fd=parent)
        try:
            os.fchmod(out,0o700)
            for name,raw in files.items():
                fd=os.open(name,os.O_WRONLY|os.O_CREAT|os.O_EXCL|os.O_NOFOLLOW,0o600,dir_fd=out)
                with os.fdopen(fd,"wb") as stream:
                    os.fchmod(stream.fileno(),0o600)
                    stream.write(raw)
        finally:
            os.close(out)
    finally:
        os.close(parent)

def main():
    action, authoritative=sys.argv[1:3]
    flow=derive(authoritative)
    if action=="emit":
        workspace=json_text(dict(format="atomloom.studio.workspace",version=1,formula=flow,inputs=json_text(samples()["comment"])))
        emit_directory(sys.argv[3],{"flow.loom":flow.encode("utf-8"),"workspace.json":workspace.encode("utf-8")})
        return
    assert action=="check"
    cli=Path(sys.argv[3]).resolve()
    def run(*args):return subprocess.run([cli,*args],capture_output=True,timeout=15)
    expected=json.loads((HERE/"expected.json").read_bytes())
    assert set(expected)=={"same","other","comment"}
    with tempfile.TemporaryDirectory(prefix="atomloom-current-photo-pair-") as tmp:
        # Exercise the public entry point, not just the implementation.
        destination=Path(tmp)/"new"
        emit=[sys.executable,"-I","-B",str(Path(__file__).resolve()),"emit",str(Path(authoritative).resolve())]
        clean=subprocess.run([*emit,str(destination)],capture_output=True,timeout=15)
        assert clean.returncode==0 and not clean.stderr and not clean.stdout
        assert destination.stat().st_mode & 0o777==0o700
        before={path.name:path.read_bytes() for path in destination.iterdir()}
        assert set(before)=={"flow.loom","workspace.json"}
        assert all(path.stat().st_mode & 0o777==0o600 for path in destination.iterdir())
        alias=Path(tmp)/"alias"
        alias.symlink_to(destination,target_is_directory=True)
        for existing in [destination,alias]:
            refused=subprocess.run([*emit,str(existing)],capture_output=True,timeout=15)
            assert refused.returncode and not refused.stdout
            assert {path.name:path.read_bytes() for path in destination.iterdir()}==before
        text,bundle,inputs=[Path(tmp)/name for name in ("flow.loom","flow.json","inputs.json")]
        text.write_text(flow)
        result=run("compile-text",text); assert result.returncode==0 and not result.stderr
        bundle.write_bytes(result.stdout)
        plan=run("contract-text",text); assert plan.returncode==0 and not plan.stderr
        assert json.loads(plan.stdout)["plan_hash"]==PLAN_PIN
        print(PLAN_PIN)
        for name,sample in samples().items():
            inputs.write_text(json_text(sample))
            a=run("run-text",text,"--input",inputs)
            b=run("run",bundle,"--input",inputs)
            if name in expected:
                assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==expected[name],name
            else:
                assert a.returncode and b.returncode and not a.stdout and not b.stdout,name
                assert json.loads(a.stderr)["code"]==json.loads(b.stderr)["code"]==("conflict" if name=="duplicate" else "invalid_input"),name
    print("Current qualified photo pair: true/true, false/false, true/false; five failures with no result, exact text/portable parity.")

if __name__=="__main__":
    main()
