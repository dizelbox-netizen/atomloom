"""Independently author a track with ElementTree; compare exact Decimal rows over CLI paths."""
from datetime import datetime, timezone
from decimal import Decimal
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET

NS="http://www.topografix.com/GPX/1/1"
def q(name):
    return f"{{{NS}}}{name}"
root = ET.Element(q("gpx"), {"version":"1.1", "creator":"Owned ElementTree fixture"})
md = ET.SubElement(root,q("metadata"))
ET.SubElement(md,q("name")).text="Искусственные координаты"
# Deliberately out-of-time order; empty tracks and segments occupy ordinal positions.
fixture = [
    [[], [("89.999999", "-180", "2025-01-03T00:00:01.100000+00:00"), ("-0.000001", "179.999999", "2025-01-01T00:00:00Z"), ("1.200060", "0", None), ("1.200060", "0", None)]],
    [],
    [[("-90","-0",None)]],
]
for track in fixture:
    t=ET.SubElement(root,q("trk"))
    for segment in track:
        seg=ET.SubElement(t,q("trkseg"))
        for y,x,at in segment:
            p=ET.SubElement(seg,q("trkpt"),lat=y,lon=x)
            if at:
                ET.SubElement(p,q("ele")).text="-3.125"
                ET.SubElement(p,q("time")).text=at
def utc(raw):
    if raw is None:
        return None
    t=datetime.fromisoformat(raw.replace("Z","+00:00")).astimezone(timezone.utc)
    clock=t.strftime("%Y-%m-%dT%H:%M:%S")
    fraction=("%06d" % t.microsecond).rstrip("0")
    return clock + ("."+fraction if fraction else "") + "Z"
def expected(source):
    result=[]
    root=ET.fromstring(source)
    for i,track in enumerate(root.findall(q("trk")),1):
        for j,seg in enumerate(track.findall(q("trkseg")),1):
            for k,point in enumerate(seg.findall(q("trkpt")),1):
                result.append(dict(track=i,segment=j,index=k,
                                   lat_e6=int(Decimal(point.get("lat"))*1_000_000),
                                   lon_e6=int(Decimal(point.get("lon"))*1_000_000),
                                   at=utc(point.findtext(q("time")))))
    return {"trackpoints":result}

def fixture_xml(prefix):
    ET.register_namespace(prefix,NS)
    return ET.tostring(root,encoding="utf-8",xml_declaration=True).decode()

here=Path(__file__).resolve().parent
binary=Path(sys.argv[1]).resolve(strict=True)
source=here/"flow.loom"
with tempfile.TemporaryDirectory(prefix="gpx-trackpoint-cli-") as tmp:
    plan, request = Path(tmp)/"flow.json",Path(tmp)/"input.json"
    compiled=subprocess.check_output([binary,"compile-text",source],timeout=15)
    assert json.loads(compiled)==json.loads((here/"flow.loom.json").read_bytes())
    plan.write_bytes(compiled)
    forms=([binary,"run-text",source,"--input",request],[binary,"run",plan,"--input",request])
    def test(text,want=None,code=None):
        request.write_text(json.dumps({"text":text}),encoding="utf-8")
        results=[subprocess.run(args,capture_output=True,timeout=15) for args in forms]
        for r in results:
            if code:
                assert r.returncode==1 and not r.stdout,r
                assert json.loads(r.stderr)["code"]==code,r
                assert json.loads(r.stderr)["node"]=="trackpoints",r
            else:
                assert r.returncode==0 and not r.stderr and json.loads(r.stdout)==want,r
        assert (results[0].stdout, results[0].stderr)==(results[1].stdout, results[1].stderr),results
    xml=fixture_xml("")
    prefixed=fixture_xml("track")
    empty=f'<gpx xmlns="{NS}" version="1.1" creator="fixture"><trk><trkseg/></trk></gpx>'
    for data in (xml,prefixed,empty):
        test(data,expected(data))
    for bad in (
        xml.replace(NS,"urn:not-gpx"),
        xml.replace('lon="-180"','lon="180"',1),
        xml.replace('lon="-180"','lon="-180" lon="0"',1),
        xml.replace("T00:00:01.100000+00:00","T00:00:01.100000-00:00",1),
        xml.replace('lat="89.999999"','lat="89.9999990"',1),
        xml.replace("</gpx>","<rte /></gpx>",1),
    ):
        assert bad!=xml
        test(bad,code="invalid_input")
    test(xml+" "*(256*1024),code="limit")
print("GPX: 3 successful and 7 failing XML inputs agree in text and portable CLI runs.")
