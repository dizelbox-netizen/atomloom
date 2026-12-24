"""Independent Python XML tree and exact source oracle, literal fixtures."""
import hashlib,json,subprocess,sys,tempfile,xml.etree.ElementTree as ET
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="xml-inter-proof-") as tmp:
    root=Path(tmp)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(loom,port,value,want=None,reject=False):
        p=root/"flow.loom";p.write_text(loom,encoding="utf8")
        j=root/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=root/"input.json";i.write_text(json.dumps({port:value},ensure_ascii=False),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,port,typ,value,want=None,reject=False):
        check(f"loom 1;\nformula saved;\ninput {port}:{typ};\nlet v={name}@1.0.0({port}=$inputs.{port});\noutput value=$steps.v;\n",port,value,{"value":want},reject)
    prefix='<?xml version="1.0" encoding="UTF-8"?>\n'
    source='<opml version="2.0"><head><title>Fixture Ω</title></head><body><outline text="folder"><outline text="A &amp; B" xmlUrl="literal:feed"/></outline><outline text="solo"/></body></opml>'
    rootxml=ET.fromstring(source)
    def outline(n):return dict(attributes=[dict(name=k,value=v) for k,v in n.attrib.items()],children=[outline(x) for x in n])
    opml=dict(version=rootxml.attrib["version"],head_title=rootxml.find("head/title").text,outlines=[outline(n) for n in rootxml.find("body")])
    check((here/"opml.loom").read_text(),"text",source,dict(document=opml,text=prefix+source+"\n"))
    atom("file.decode_opml_outline_tree","text","string","<!DOCTYPE opml>"+source,reject=True)
    atom("file.encode_opml_outline_tree","document","object",{**opml,"outlines":[dict(attributes=[],children=[])]},reject=True)
    ns="http://xspf.org/ns/0/";xspf=f'<playlist version="1" xmlns="{ns}"><title>Demo</title><trackList><track><location>literal:one</location><identifier>id:1</identifier><title>Ω</title><trackNum>1</trackNum><duration>9223372036854775807</duration></track></trackList></playlist>'
    x=ET.fromstring(xspf);q=lambda name:f"{{{ns}}}{name}";tr=x.find(q("trackList")).find(q("track"))
    xp=dict(title=x.find(q("title")).text,tracks=[dict(locations=[n.text for n in tr.findall(q("location"))],identifiers=[n.text for n in tr.findall(q("identifier"))],title=tr.find(q("title")).text,track_num=int(tr.find(q("trackNum")).text),duration_ms=int(tr.find(q("duration")).text))])
    atom("file.decode_xspf_playlist","text","string",xspf,xp)
    atom("file.encode_xspf_playlist","document","object",xp,prefix+xspf+"\n")
    atom("file.decode_xspf_playlist","text","string",xspf.replace('xmlns="'+ns+'"',''),reject=True)
    atom("file.encode_xspf_playlist","document","object",{**xp,"tracks":[{**xp["tracks"][0],"locations":[]}]},reject=True)
    ns="http://www.opengis.net/kml/2.2";source=f'<kml xmlns="{ns}"><Document><name>Fixture</name><Placemark><name>A</name><Point><coordinates>-180,90,-0.125</coordinates></Point></Placemark><Placemark><description>B &amp; C</description><Point><coordinates>179.999999999999999999,0</coordinates></Point></Placemark></Document></kml>'
    x=ET.fromstring(source);q=lambda name:f"{{{ns}}}{name}";doc=x.find(q("Document"));points=[]
    for pm in doc.findall(q("Placemark")):
        coords=pm.find(q("Point")).find(q("coordinates")).text.split(",")
        point=dict(zip(["longitude","latitude","altitude"],coords))
        for k in ["name","description"]:
            z=pm.find(q(k))
            if z is not None:point[k]=z.text
        points.append(point)
    km=dict(name=doc.find(q("name")).text,points=points)
    check((here/"kml.loom").read_text(),"text",source,dict(document=km,text=prefix+source+"\n"))
    atom("file.decode_kml_point_document","text","string",source.replace("-180,90,-0.125","-180.1,90"),reject=True)
    atom("file.encode_kml_point_document","document","object",{**km,"points":[dict(longitude="0",latitude="-90.1")]},reject=True)
print("PASS six exact read/write outcomes and six whole refusals both DSL")
