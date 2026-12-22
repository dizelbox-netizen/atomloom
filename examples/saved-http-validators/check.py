"""Independent Python regex and opaque-value equality oracle."""
import json
from pathlib import Path
import re
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE=Path(__file__).resolve().parent
TAG=r'(W/)?"([!#-~]{0,255})"'
LIST=rf'{TAG}(?:[ \t]*,[ \t]*{TAG})*'
MAIN=dict(request_values=['W/"fixture,2", "prior"'],current_values=['"fixture,2"'],exists=True)


def tag(value):
    m=re.fullmatch(TAG,value.strip(" \t"))
    assert m is not None
    return dict(weak=m[1] is not None,opaque=m[2])


def compare(request_values,current_values,exists):
    assert exists or not current_values
    raw=request_values[0].strip(" \t")
    if raw=="*":
        return dict(matched=exists,basis="wildcard" if exists else "none")
    assert re.fullmatch(LIST,raw)
    target=tag(current_values[0])["opaque"] if current_values else None
    values={m[2] for m in re.finditer(TAG,raw)}
    return dict(matched=target in values,basis="weak" if target in values else "none")


def verify(binary,scratch):
    inp=scratch/"input.json"
    names=("flow","decode")
    portable={name:scratch/(name+".json") for name in names}

    def cli(*args,denied=False):
        p=subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20)
        if denied:
            assert p.returncode==1 and not p.stdout,"refusal emitted partial output"
        else:
            assert p.returncode==0 and not p.stderr,"native invocation failed"
        return p.stdout

    for name in names:
        portable[name].write_bytes(cli("compile-text",HERE/(name+".loom")))

    def run(name,data,expected=None,denied=False):
        inp.write_text(json.dumps(data),encoding="utf8")
        a=cli("run-text",HERE/(name+".loom"),"--input",inp,denied=denied)
        b=cli("run",portable[name],"--input",inp,denied=denied)
        assert a==b
        if not denied:
            assert json.loads(a)==expected

    val=(HERE/"input.json").read_bytes().decode()
    assert json.loads(val)==MAIN
    assert json.loads((HERE/"expected.json").read_bytes())==dict(result=compare(**MAIN))
    assert json.loads((HERE/"workspace.json").read_bytes())==dict(format="atomloom.studio.workspace",
        version=1,formula=(HERE/"flow.loom").read_bytes().decode(),inputs=val)
    for v in ('""',' W/"a,b\\c" ', '"A%2Cb"','"'+"x"*255+'"'):
        run("decode",dict(values=[v]),dict(tag=tag(v)))
    for v in ([],[True],["*"],['"a","b"'],['w/"a"'],['"a b"'],['"ñ"'],['"'+"x"*256+'"']):
        run("decode",dict(values=v),denied=True)
    for data in (MAIN,
                 dict(MAIN,current_values=['W/"Fixture,2"']),
                 dict(MAIN,request_values=['""'],current_values=['W/""']),
                 dict(MAIN,request_values=['"alpha"'],current_values=[]),
                 dict(MAIN,request_values=["*"],current_values=[]),
                 dict(MAIN,request_values=["*"],current_values=[],exists=False),
                 dict(MAIN,request_values=['"x",'*31+'"fixture,2"']),
                 dict(MAIN,request_values=['"a,b\\c"'],current_values=['W/"a,b\\c"'])):
        run("flow",data,dict(result=compare(**data)))
    for change in (dict(request_values=['W/"fixture,2",?']),dict(request_values=['"fixture,2",']),
                   dict(request_values=['*"x"']),dict(request_values=['"x",, "y"']),
                   dict(request_values=['"x", *']),dict(request_values=['"x",'*32+'"fixture,2"']),
                   dict(request_values=['"x"','"y"']),dict(request_values=[]),
                   dict(request_values=[' '*8193]),dict(exists=False),
                   dict(current_values=['"a"','"b"']),dict(current_values=['"a b"'])):
        run("flow",dict(MAIN,**change),denied=True)


if __name__=="__main__":
    if sys.argv[1:]==["--oracle-only"]:
        assert tag('W/"a,b\\c"')==dict(weak=True,opaque="a,b\\c")
        assert compare(**MAIN)==dict(matched=True,basis="weak")
        assert compare(['"a"'],['W/"A"'],True)==dict(matched=False,basis="none")
        assert compare(["*"],[],True)==dict(matched=True,basis="wildcard")
        assert compare(["*"],[],False)==dict(matched=False,basis="none")
        assert json.loads((HERE/"expected.json").read_bytes())==dict(result=compare(**MAIN))
        print("Independent exact validator oracle verified.")
    else:
        if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
            raise SystemExit("usage: check.py /absolute/path/to/atomloom")
        with TemporaryDirectory(prefix="atomloom-etag-") as directory:
            verify(Path(sys.argv[1]),Path(directory))
        print("Saved validators: 12 exact text/portable cases, 20 dual no-output refusals.")
