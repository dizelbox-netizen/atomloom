from collections import Counter
import json
from pathlib import Path
import subprocess
import sys
import tempfile

D=Path(__file__).resolve().parent
KINDS={dict:"object",list:"array",str:"string",int:"int64",bool:"bool",type(None):"null"}

def reference(text):
    def unique(pairs):
        result={}
        for k,v in pairs:
            if k in result:
                raise ValueError("duplicate JSON member")
            result[k]=v
        return result
    by_path={}
    def visit(path,value):
        by_path.setdefault(path,Counter())[KINDS[type(value)]]+=1
        if type(value) is dict:
            for key in sorted(value):
                visit(path+(("member",key),),value[key])
        elif type(value) is list:
            for v in value:
                visit(path+(("item",None),),v)
    visit((("root",None),),json.loads(text,object_pairs_hook=unique))
    ids={path:i for i,path in enumerate(by_path,1)}
    return {"paths":[{"index":ids[path],"parent":ids.get(path[:-1],0),"edge":path[-1][0],
                       "key":path[-1][1],"occurrences":sum(counts.values()),
                       "kinds":{kind:counts[kind] for kind in KINDS.values()}}
                       for path,counts in by_path.items()]}

def main():
    src=D/"flow.loom"; raw=(D/"input.json").read_bytes(); text=json.loads(raw)["text"]
    ws=json.loads((D/"workspace.json").read_bytes())
    assert ws["formula"].encode()==src.read_bytes() and ws["inputs"].encode()==raw
    assert reference(text)==json.loads((D/"expected.json").read_bytes())
    ordered=json.dumps(json.loads(text),sort_keys=True)
    cap=json.dumps({"k%d"%i:i for i in range(511)})
    positives=[text,ordered,"null","-9223372036854775808","[]",'{"a":[],"b":{}}',
               r'{"\ud83d\ude03":"\\ud800","é":"a\"b"}',cap]
    negatives=[r'{"a":0,"\u0061":1}','{"head":true,"tail":[1,{"x":1,"x":2}]}',
               '[1.0]','[1e2]','[9223372036854775808]',r'{"\ud800":0}',r'["\udc00"]',
               r'["\ud800\u0123"]','true false',json.dumps({"é"*129:0}),
               json.dumps({"k%d"%i:i for i in range(512)}),
               "["*48+"0"+"]"*48,"["+"0,"*32767+"0]"]
    if sys.argv[1:]==["--oracle-only"]:
        assert reference(ordered)==reference(text)
        assert [len(reference(x)["paths"]) for x in positives]==[8,8,1,1,1,3,3,512]
        print("Independent Python path-tuple oracle matches handwritten eight rows and variant cardinalities.")
        return
    binary=Path(sys.argv[1])
    assert binary.is_absolute()
    def cli(*argv):
        return subprocess.run([binary,*argv],stdin=subprocess.DEVNULL,capture_output=True,timeout=15)
    with tempfile.TemporaryDirectory() as temp:
        compiled=cli("compile-text",src)
        assert compiled.returncode==0 and compiled.stdout,compiled.stderr
        portable,inp=Path(temp)/"flow.json",Path(temp)/"input.json"
        portable.write_bytes(compiled.stdout)
        for denied,group in ((False,positives),(True,negatives)):
            for case in group:
                inp.write_text(json.dumps({"text":case}),encoding="utf-8")
                a=cli("run-text",src,"--input",inp)
                b=cli("run",portable,"--input",inp)
                if denied:
                    assert a.returncode==b.returncode==1 and not a.stdout and not b.stdout
                else:
                    assert a.returncode==b.returncode==0,(a.stderr,b.stderr)
                    assert a.stdout==b.stdout and json.loads(a.stdout)==reference(case)
    print("JSON path profile: 8 exact positives and 13 no-output refusals, text and portable.")

if __name__=="__main__":
    main()
