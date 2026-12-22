"""Independent owned SQLite in-memory capture; optional native parity."""
from copy import deepcopy
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
SQLITE = "/usr/bin/sqlite3"
DDL = {
    "old": "CREATE UNIQUE INDEX ix ON t(a COLLATE NOCASE DESC,b ASC)",
    "new": "CREATE INDEX ix ON t(b DESC,a COLLATE RTRIM ASC)",
    "partial": "CREATE INDEX ix ON t(a) WHERE b>0",
    "expression": "CREATE INDEX ix ON t(lower(a))",
}


def capture(case):
    schema = "CREATE TABLE t(a TEXT,b INTEGER);" + DDL[case] + ";"
    def query(statement):
        return json.loads(subprocess.check_output([SQLITE,"-json",":memory:",schema+statement],timeout=5))
    ix = query("SELECT * FROM pragma_index_list('t');")
    x = query("SELECT * FROM pragma_index_xinfo('ix');")
    return [dict(r,table="t",column_count=len(x)) for r in ix], [dict(r,table="t",index="ix") for r in x]


def inputs(before,after):
    return dict(zip(("before_indexes","before_columns","after_indexes","after_columns"),(*before,*after),strict=True))


def expected():
    def col(name,coll,desc):
        return dict(column=name,collation=coll,descending=desc)
    before=dict(index="ix",table="t",origin="c",unique=True,columns=[col("a","NOCASE",True),col("b","BINARY",False)])
    after=dict(index="ix",table="t",origin="c",unique=False,columns=[col("b","BINARY",True),col("a","RTRIM",False)])
    return {"changes":[dict(row=before,before=1,after=0,delta=-1),dict(row=after,before=0,after=1,delta=1)]}


def main(tool=None):
    old,new,partial,expression=(capture(k) for k in DDL)
    assert old[0][0]["unique"]==1 and new[0][0]["unique"]==0
    assert [(r["name"],r["coll"],r["desc"]) for r in old[1] if r["key"]]==[("a","NOCASE",1),("b","BINARY",0)]
    assert [(r["name"],r["coll"],r["desc"]) for r in new[1] if r["key"]]==[("b","BINARY",1),("a","RTRIM",0)]
    assert partial[0][0]["partial"]==1 and any(r["cid"]==-2 for r in expression[1])
    assert json.loads((HERE/"input.json").read_bytes())==inputs(old,new)
    assert json.loads((HERE/"expected.json").read_bytes())==expected()
    if tool is None:
        print("System SQLite actual synthetic captures and independent expected values verified.")
        return
    with TemporaryDirectory(prefix="atomloom-index-projection-") as tmp:
        tmp=Path(tmp)
        portable,data=tmp/"portable.json",tmp/"input.json"
        source=HERE/"flow.loom"
        def run(*args):
            return subprocess.run([tool,*args],cwd=tmp,capture_output=True,timeout=10)
        compiled=run("compile-text",source)
        assert compiled.returncode==0 and not compiled.stderr, compiled.stderr
        portable.write_bytes(compiled.stdout)
        assert run("contract-text",source).stdout==run("contract",portable).stdout
        def verify(a,b,want=None):
            data.write_text(json.dumps(inputs(a,b)),encoding="utf-8")
            results=[run(mode,document,"--input",data) for mode,document in (("run-text",source),("run",portable))]
            if want is None:
                assert all(x.returncode==1 and not x.stdout and json.loads(x.stderr)["code"]=="invalid_input" for x in results)
            else:
                assert all(x.returncode==0 and not x.stderr for x in results) and results[0].stdout==results[1].stdout
                assert json.loads(results[0].stdout)==want
        verify(old,new,expected())
        verify(old,(list(reversed(old[0])),list(reversed(old[1]))),{"changes":[]})
        verify(old,partial)
        verify(old,expression)
        verify(old,(new[0],new[1][:-1]))
        verify(old,(new[0],new[1][1:]))
        verify(old,(new[0],new[1]+new[1][:1]))
        orphan=deepcopy(new)
        orphan[1][0]["index"]="not_declared"
        verify(old,orphan)
    print("Saved SQLite index projection: actual captures, exact text/portable equality, strict profile refusals.")


if __name__=="__main__":
    if len(sys.argv)>2:
        raise SystemExit("usage: check.py [BUILT_ATOMLOOM]")
    main(Path(sys.argv[1]).resolve(strict=True) if len(sys.argv)==2 else None)
