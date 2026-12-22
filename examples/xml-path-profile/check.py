import json
from pathlib import Path
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET

D=Path(__file__).resolve().parent

def reference(text):
    paths={}
    def visit(element, ancestors):
        full=ancestors+(element.tag,)
        if full not in paths:
            namespace,_,local=element.tag[1:].rpartition("}") if element.tag.startswith("{") else ("","",element.tag)
            paths[full]={"index":len(paths)+1,"parent":paths[ancestors]["index"] if ancestors else 0,
                         "namespace":namespace,"local":local,"occurrences":0,
                         "with_children":0,"with_attributes":0,"with_direct_text":0}
        result=paths[full]
        result["occurrences"]+=1
        result["with_children"]+=bool(len(element))
        result["with_attributes"]+=bool(element.attrib)
        result["with_direct_text"]+=any(v and v.strip(" \t\r\n") for v in [element.text]+[c.tail for c in element])
        for child in element:
            visit(child,full)
    visit(ET.fromstring(text),())
    return {"paths":list(paths.values())}

def main():
    src=D/"flow.loom"; raw=(D/"input.json").read_bytes(); text=json.loads(raw)["text"]
    ws=json.loads((D/"workspace.json").read_bytes())
    assert ws["formula"].encode()==src.read_bytes() and ws["inputs"].encode()==raw
    assert reference(text)==json.loads((D/"expected.json").read_bytes())
    positives=[text, "<x/>", "<x><y/> after <y><z/></y></x>",
               '<r xmlns="urn:one"><w/><g xmlns="urn:two"><w/><w xmlns="urn:one"/></g></r>',
               '<r xmlns:p="urn:a"><p:tag/><x xmlns:p="urn:b"><p:tag/></x><p:tag/></r>',
               "<r>"+"".join("<x%d/>"%i for i in range(511))+"</r>"]
    negatives=["<x/><y/>","<x><q:z/></x>",'<x a="v" a="w"/>',"<x><ok/><bad></x>",
               "<!DOCTYPE x><x/>","<x>&unknown;</x>","<x/><?a b?>",
               positives[-1].replace("</r>","<added/></r>"),
               positives[-1].replace("<r>",'<r xmlns="'+"z"*4096+'">')]
    if sys.argv[1:]==["--oracle-only"]:
        assert [len(reference(x)["paths"]) for x in positives]==[5,1,3,5,4,512]
        print("Independent ElementTree oracle matches handwritten five rows and variant path cardinalities.")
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
    print("XML path profile: 6 exact positives and 9 no-output refusals, text and portable.")

if __name__=="__main__":
    main()
