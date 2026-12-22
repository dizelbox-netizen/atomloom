"""Independent fixture and distance oracle for the stock-atom GPX composition."""
from decimal import Decimal
import json
import math
from pathlib import Path
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET

NS = "http://www.topografix.com/GPX/1/1"
R = 6_371_000
ET.register_namespace("",NS)
def q(name):
    return f"{{{NS}}}{name}"
def gpx(tracks):
    root=ET.Element(q("gpx"),version="1.1",creator="Owned Segment Fixture")
    for segments in tracks:
        track=ET.SubElement(root,q("trk"))
        for points in segments:
            segment=ET.SubElement(track,q("trkseg"))
            for point in points:
                y,x,*times=point
                p=ET.SubElement(segment,q("trkpt"),lat=y,lon=x)
                if times:
                    ET.SubElement(p,q("time")).text=times[0]
    return ET.tostring(root,encoding="utf-8",xml_declaration=True).decode()
def metres(a,b):
    y1,x1,y2,x2=map(math.radians, map(float,(*a,*b)))
    dx=(x2-x1+math.pi)%(2*math.pi)-math.pi
    # Independent haversine, not AtomLoom's vector cross/dot formula.
    square=math.sin((y2-y1)/2)**2+math.cos(y1)*math.cos(y2)*math.sin(dx/2)**2
    angle=2*math.asin(math.sqrt(min(1,max(0,square))))
    return math.floor(R*angle+0.5)
def oracle(text):
    root=ET.fromstring(text)
    rows=[]
    for t,track in enumerate(root.findall(q("trk")),1):
        for s,segment in enumerate(track.findall(q("trkseg")),1):
            points=[tuple(Decimal(pt.attrib[k]) for k in ("lat","lon")) for pt in segment.findall(q("trkpt"))]
            if points:
                length=sum(metres(a,b) for a,b in zip(points,points[1:]))
                rows.append(dict(track=t,segment=s,point_count=len(points),length_m=length))
    return {"segments":rows}

here=Path(__file__).resolve().parent
binary=Path(sys.argv[1]).resolve(strict=True)
source=here/"flow.loom"
with tempfile.TemporaryDirectory(prefix="gpx-segment-cli-") as tmp:
    plan, request=Path(tmp)/"flow.json", Path(tmp)/"input.json"
    compiled=subprocess.check_output([binary,"compile-text",source],timeout=15)
    assert json.loads(compiled)==json.loads((here/"flow.loom.json").read_bytes())
    plan.write_bytes(compiled)
    forms=([binary,"run-text",source,"--input",request],[binary,"run",plan,"--input",request])
    def test(text, negative=False):
        request.write_text(json.dumps({"text":text}),encoding="utf-8")
        results=[subprocess.run(args,capture_output=True,timeout=15) for args in forms]
        for r in results:
            if negative:
                assert r.returncode==1 and not r.stdout,r
                assert json.loads(r.stderr)["node"]=="bounded_points",r
            else:
                assert r.returncode==0 and not r.stderr and json.loads(r.stdout)==oracle(text),r
        assert (results[0].stdout,results[0].stderr)==(results[1].stdout,results[1].stderr),results
    separate=gpx([
        [[],[("0","0","2025-01-02T00:00:00Z"),("0","1","2025-01-01T00:00:00Z"),("0","1")],[("65","120")]],
        [],
        [[("0","179.999000"),("0","-179.999000"),("0","-179.998000")]],
    ])
    assert [row["length_m"] for row in oracle(separate)["segments"]]==[111195,0,333]
    test(separate)
    test(gpx([[[("0","0"),("0","-180")]]])) # antipodal
    test(gpx([[[],[]],[]]))
    test(gpx([[[] for _ in range(511)]+[[("0","0"),("0","1")]]])) # largest segment ordinal
    test(gpx([[[] for _ in range(510)]+[[("0","0")]], [[("45","90"),("45","91")]]])) # last/next track keys
    test(gpx([[[("0","0")]*128]]))
    test(gpx([[[("0","0")]*129]]),negative=True)
print("GPX segment summary: 6 successful and 1 over-cap synthetic input agree in text and portable formats.")
