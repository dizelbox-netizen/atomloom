"""Independent TIFF writer and exact native orientation oracle."""
import base64
import json
from pathlib import Path
import struct
import subprocess
import sys
import tempfile

here=Path(__file__).resolve().parent

def segment(payload):
    return b"\xff\xe1"+struct.pack(">H",len(payload)+2)+payload

def strip_exif(jpeg):
    assert jpeg[:2]==b"\xff\xd8"
    parts=[jpeg[:2]]
    cursor=2
    while True:
        code=jpeg[cursor:cursor+2]
        if code==b"\xff\xda":
            return b"".join(parts)+jpeg[cursor:]
        assert len(code)==2 and code[0]==255
        size=struct.unpack_from(">H",jpeg,cursor+2)[0]
        end=cursor+2+size
        assert 4<=end-cursor<=len(jpeg)-cursor
        if code!=b"\xff\xe1" or not jpeg[cursor+4:end].startswith(b"Exif\0\0"):
            parts.append(jpeg[cursor:end])
        cursor=end

def insert(base,*segments):
    return base[:2]+b"".join(segments)+base[2:]

def exif(order,value=None,duplicates=1):
    marker=b"II" if order=="<" else b"MM"
    entries=[struct.pack(order+"HHI",271,2,12)+b"\xff\xff\xff\xff"] # Opaque Make offset, must not be read.
    if value is not None:
        entries.extend([struct.pack(order+"HHIH",274,3,1,value)+b"\0\0"]*duplicates)
    return b"Exif\0\0"+marker+struct.pack(order+"HIH",42,8,len(entries))+b"".join(entries)+bytes(4)

def main():
    cli=Path(sys.argv[1]).resolve(strict=True)
    checked=base64.b64decode(json.loads((here/"input.json").read_text())["jpeg_base64"],validate=True)
    base=strip_exif(checked)
    with tempfile.TemporaryDirectory() as tmp:
        root=Path(tmp);data=root/"input.json";portable=root/"portable.json"
        flow=here/"flow.loom"
        portable.write_bytes(subprocess.check_output([cli,"compile-text",flow],timeout=10))
        def run(raw,mode):
            data.write_text(json.dumps(dict(jpeg_base64=base64.b64encode(raw).decode())))
            return subprocess.run([cli,"run" if mode else "run-text",portable if mode else flow,"--input",data],capture_output=True,timeout=10)
        def check(raw,v):
            x,y=(3,7) if v and v>=5 else (7,3)
            expected=dict(geometry=dict(orientation=v,stored_width=7,stored_height=3,display_width=x,display_height=y))
            for mode in (False,True):
                response=run(raw,mode)
                assert response.returncode==0,response.stderr
                assert json.loads(response.stdout)==expected,response.stdout
        check(checked,6)
        check(base,None)
        check(insert(base,segment(b"unrelated APP1")),None)
        check(insert(base,segment(exif(">",None))),None)
        for order in (">","<"):
            for v in range(1,9):
                check(insert(base,segment(exif(order,v))),v)
        for bad in [insert(base,segment(exif(">",6)),segment(exif("<",6))),
                    insert(base,segment(exif(">",6,2))),insert(base,segment(exif("<",0))),
                    insert(base,segment(exif("<",9))),insert(base,segment(b"Exif\0wrong")),
                    insert(base,segment(b"Exif\0\0MM"+struct.pack(">HI",42,0xfffffffe))),
                    insert(base,b"\xff\xe1\xff\xffshort")]:
            r=run(bad,False)
            assert r.returncode and not r.stdout
        if "--sips" in sys.argv[2:]:
            file=root/"synthetic.jpg";file.write_bytes(checked)
            report=subprocess.check_output(["/usr/bin/sips","-g","pixelWidth","-g","pixelHeight",file],text=True,timeout=10)
            assert "pixelWidth: 7" in report and "pixelHeight: 3" in report
            print("sips stored width/height: 7×3")
    print("All 8 orientation values in both TIFF byte orders; exact text/portable geometry, malformed refusal")

if __name__=="__main__":
    main()
