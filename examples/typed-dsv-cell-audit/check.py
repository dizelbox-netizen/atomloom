"""Independent Python CSV lexical audit with manually pinned physical coordinates."""
import csv
from io import StringIO
import json
from pathlib import Path
import re
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE=Path(__file__).resolve().parent
TEXT='id,note,units,ready\r\n0007,"Ёж, North\r\nстрока",01,TRUE\r\n\r\n0008,Мир,-9223372036854775808,false\r\n0009,Ёж,9223372036854775808,true\r\n'
SCHEMA={"id":"string","note":"string","units":"int64","ready":"bool"}
MAIN=dict(text=TEXT,delimiter="comma",schema=SCHEMA,example_limit=2)
POSITIONS={(1,3):(3,15),(1,4):(3,18),(3,3):(6,11)}


def accepts(value,kind):
    if kind=="string":
        return True
    if kind=="bool":
        return value in ("true","false")
    assert kind=="int64"
    return re.fullmatch(r"0|-?[1-9][0-9]*",value) is not None and -(1<<63)<=int(value)<(1<<63)


def oracle(text,delimiter,schema,example_limit,positions=None):
    sep={"comma":",","tab":"\t","semicolon":";"}[delimiter]
    reader=csv.reader(StringIO(text,newline=""),delimiter=sep,strict=True)
    header=next(reader)
    assert set(header)==set(schema) and len(header)==len(schema)
    rows=bad_rows=bad_cells=0
    issues=[]
    for vals in reader:
        if vals==[]:
            continue
        assert len(vals)==len(header)
        rows+=1
        invalid=False
        for i,(name,value) in enumerate(zip(header,vals),1):
            kind=schema[name]
            if accepts(value,kind):
                continue
            invalid=True
            bad_cells+=1
            if len(issues)<example_limit:
                line,column=positions[(rows,i)]
                assert text.splitlines()[line-1].encode()[column-1:].startswith(value.encode())
                issues.append(dict(record=rows,field=i,line=line,byte_column=column,expected=kind))
        bad_rows+=invalid
    return dict(audit=dict(row_count=rows,invalid_rows=bad_rows,invalid_cells=bad_cells,
                           truncated=bad_cells>len(issues),issues=issues))


def verify(binary,scratch):
    flow=HERE/"flow.loom"
    inp,portable=scratch/"input.json",scratch/"portable.json"

    def cli(*args,denied=False):
        p=subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20)
        if denied:
            assert p.returncode==1 and not p.stdout,"structural refusal returned data"
        else:
            assert p.returncode==0 and not p.stderr,"unexpected native failure"
        return p.stdout

    portable.write_bytes(cli("compile-text",flow))

    def run(data,positions=None,denied=False):
        inp.write_text(json.dumps(data,ensure_ascii=False),encoding="utf8")
        a=cli("run-text",flow,"--input",inp,denied=denied)
        b=cli("run",portable,"--input",inp,denied=denied)
        assert a==b
        if not denied:
            assert json.loads(a)==oracle(**data,positions=positions)

    for cap in (0,1,2,3,128):
        run(dict(MAIN,example_limit=cap),POSITIONS)
    run(dict(MAIN,text="id;note;units;ready\n0007;Склад;9223372036854775807;true\n",delimiter="semicolon"))
    run(dict(MAIN,text="id\tnote\tunits\tready\n",delimiter="tab"))
    s=dict(text="id\tnote\tunits\tready\n0007\tСклад\t-0\tTrue\n",delimiter="tab",schema=SCHEMA,example_limit=2)
    run(s,{(1,3):(2,17),(1,4):(2,20)})
    for change in (
        dict(text=TEXT+"ragged\n",example_limit=0),
        dict(text=TEXT+'x,"unclosed',example_limit=0),
        dict(text="id,note,units,units\n"),
        dict(text="id,note,units,changed\n"),
        dict(delimiter="pipe"),dict(example_limit=-1),dict(example_limit=129),
        dict(text="id,note,units,ready\n0007,"+"x"*65537+",0,true\n"),
        dict(schema=dict(SCHEMA,ready="float")),
    ):
        run(dict(MAIN,**change),denied=True)


if __name__=="__main__":
    raw=(HERE/"input.json").read_bytes().decode()
    assert json.loads(raw)==MAIN
    assert json.loads((HERE/"expected.json").read_bytes())==oracle(**MAIN,positions=POSITIONS)
    assert json.loads((HERE/"workspace.json").read_bytes())==dict(format="atomloom.studio.workspace",version=1,
        formula=(HERE/"flow.loom").read_bytes().decode(),inputs=raw)
    assert oracle(text="id\tnote\tunits\tready\n0007\tСклад\t-0\tTrue\n",delimiter="tab",schema=SCHEMA,
                  example_limit=2,positions={(1,3):(2,17),(1,4):(2,20)})["audit"]["invalid_cells"]==2
    if sys.argv[1:]==["--oracle-only"]:
        print("Independent lexical CSV oracle and physical UTF-8 positions verified.")
    else:
        if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
            raise SystemExit("usage: check.py /absolute/path/to/atomloom")
        with TemporaryDirectory(prefix="atomloom-typed-cell-audit-") as directory:
            verify(Path(sys.argv[1]),Path(directory))
        print("DSV typed cell audit: eight exact text/portable cases, nine dual no-output refusals.")
