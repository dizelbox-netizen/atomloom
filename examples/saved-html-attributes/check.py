"""An independent HTMLParser oracle for the closed synthetic fixture grammar."""
from html.parser import HTMLParser
import json
from pathlib import Path
import string
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE=Path(__file__).resolve().parent
HTML='''<main>
<a href="/saved?x=1&amp;y=2" data-key="0007" data-unrelated="do-not-return">private text</a>
<section><a href="" title="">not projected</a></section>
<template><a href="/pruned">not projected</a></template>
<svg><a href="/pruned">not projected</a></svg>
<a title="Ёж &#x2116; 2" href="https://not-followed.test/">not projected</a>
<a data-key="0008">not projected</a>
</main>'''
MAIN=dict(html=HTML,selector="main a",attributes=["href","data-key","title"])


class Parsed(HTMLParser):
    def __init__(self,tag,outer,names):
        super().__init__(convert_charrefs=True)
        self.context=[]
        self.matches=[]
        self.tag,self.outer,self.names=tag,outer,names

    def handle_starttag(self,tag,attrs):
        stack=self.context.copy()
        self.context.append(tag)
        if self.tag!=tag or (self.outer and self.outer not in stack):
            return
        if set(self.context)&{"template","svg","math","script","style"}:
            return
        exact={}
        for name,value in attrs:
            exact.setdefault(name,"" if value is None else value)
        self.matches.append(dict(tag=tag,attributes={n:exact.get(n) for n in self.names}))

    def handle_endtag(self,tag):
        assert self.context.pop()==tag


def oracle(data):
    parts=data["selector"].split()
    assert 1<=len(parts)<=2 and all(set(v)<=set(string.ascii_lowercase) for v in parts)
    p=Parsed(parts[-1],parts[0] if len(parts)>1 else None,data["attributes"])
    p.feed(data["html"])
    p.close()
    assert not p.context
    return dict(matches=p.matches)


def verify(binary,scratch):
    flow=HERE/"flow.loom"
    portable,inp=scratch/"portable.json",scratch/"input.json"

    def cli(*args,denied=False):
        p=subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20)
        if denied:
            assert p.returncode==1 and not p.stdout,"partial output on refusal"
        else:
            assert p.returncode==0 and not p.stderr,"unexpected native failure"
        return p.stdout

    portable.write_bytes(cli("compile-text",flow))
    raw=(HERE/"input.json").read_bytes().decode()
    assert json.loads(raw)==MAIN
    assert json.loads((HERE/"expected.json").read_bytes())==oracle(MAIN)
    assert json.loads((HERE/"workspace.json").read_bytes())==dict(
        format="atomloom.studio.workspace",version=1,formula=flow.read_bytes().decode(),inputs=raw)

    def run(data,denied=False):
        inp.write_text(json.dumps(data),encoding="utf8")
        a=cli("run-text",flow,"--input",inp,denied=denied)
        b=cli("run",portable,"--input",inp,denied=denied)
        assert a==b
        if not denied:
            assert json.loads(a)==oracle(data)

    nested="<div id=saved>"*6+"x"*100000+"</div>"*6
    for case in (
        MAIN,dict(MAIN,selector="main p"),dict(MAIN,attributes=["missing"]),
        dict(html=nested,selector="div",attributes=["id"]),
        dict(html='<a href="/first" HREF="/second" download></a>',selector="a",attributes=["href","download"]),
        dict(html='<a id=ok data-unrelated="'+"x"*5000+'"></a>',selector="a",attributes=["id"]),
    ):
        run(case)
    for change in (
        dict(attributes=[]),dict(attributes=["href","href"]),dict(attributes=["HREF"]),
        dict(attributes=[True]),dict(attributes=["x:local"]),dict(attributes=["a"*65]),
        dict(attributes=["a"+str(i) for i in range(17)]),dict(selector="a:hover"),
        dict(html='<a href="ok"></a><a href="'+"x"*4097+'"></a>',selector="a"),
        dict(html="<a></a>"*257,selector="a"),
    ):
        run(dict(MAIN,**change),denied=True)


if __name__=="__main__":
    if sys.argv[1:]==["--oracle-only"]:
        got=oracle(MAIN)
        assert got==json.loads((HERE/"expected.json").read_bytes())
        rows=got["matches"]
        assert rows[0]["attributes"]=={"href":"/saved?x=1&y=2","data-key":"0007","title":None}
        assert rows[1]["attributes"]=={"href":"","data-key":None,"title":""}
        assert rows[2]["attributes"]["title"]=="Ёж № 2" and rows[3]["attributes"]["href"] is None
        print("Independent HTMLParser oracle: exact four projected rows verified.")
    else:
        if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
            raise SystemExit("usage: check.py /absolute/path/to/atomloom")
        with TemporaryDirectory(prefix="atomloom-html-attribute-projection-") as directory:
            verify(Path(sys.argv[1]),Path(directory))
        print("HTML attributes: six exact both-mode fixtures, ten dual no-output refusals.")
