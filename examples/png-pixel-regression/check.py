"""Independent PNG byte writer and mask pixel reader; only owned synthetic data."""
import base64
import binascii
import json
from pathlib import Path
import struct
import subprocess
import sys
import tempfile
import zlib

HERE = Path(__file__).resolve().parent
SIGNATURE = b"\x89PNG\r\n\x1a\n"

def chunk(name, payload):
    return struct.pack(">I", len(payload)) + name + payload + struct.pack(">I", binascii.crc32(name + payload))

def rgba(width, height, changes):
    pixels = [[(0, 0, 0, 0) for _ in range(width)] for _ in range(height)]
    for x, y, sample in changes:
        pixels[y][x] = sample
    header = struct.pack(">IIBBBBB", width, height, 8, 6, 0, 0, 0)
    filtered = b"".join(bytes([0]) + bytes(c for p in row for c in p) for row in pixels)
    return SIGNATURE + chunk(b"IHDR", header) + chunk(b"IDAT", zlib.compress(filtered)) + chunk(b"IEND", b"")

def paeth(a, b, c):
    t = a+b-c
    return min((a,b,c), key=lambda i: abs(t-i))

def gray_pixels(png):
    assert png.startswith(SIGNATURE)
    chunks, pos = [], 8
    while pos < len(png):
        n = struct.unpack_from(">I", png, pos)[0]
        name, payload = png[pos+4:pos+8], png[pos+8:pos+8+n]
        assert struct.unpack_from(">I", png, pos+8+n)[0] == binascii.crc32(name+payload)
        pos += 12+n
        chunks.append((name,payload))
    assert [n for n,_ in chunks] == [b"IHDR"] + [b"IDAT"] * (len(chunks)-2) + [b"IEND"]
    w,h,depth,kind,*rest = struct.unpack(">IIBBBBB",chunks[0][1])
    assert (w,h,depth,kind,rest) == (5,4,8,0,[0,0,0])
    raw = zlib.decompress(b"".join(v for _,v in chunks[1:-1]))
    assert len(raw) == h*(w+1)
    prev, matrix, pos = [0]*w, [], 0
    for _ in range(h):
        typ = raw[pos]
        assert 0 <= typ <= 4
        row = []
        for x, value in enumerate(raw[pos+1:pos+w+1]):
            a,b,c = row[x-1] if x else 0, prev[x], prev[x-1] if x else 0
            pred = (0,a,b,(a+b)//2,paeth(a,b,c))[typ]
            row.append((value+pred)%256)
        pos += w+1
        matrix.append(row)
        prev = row
    return matrix

def main():
    cli = Path(sys.argv[1]).resolve(strict=True)
    before, after = rgba(5,4,[]), rgba(5,4,[(1,0,(200,0,0,0)),(3,2,(0,0,0,255))])
    with tempfile.TemporaryDirectory() as temp:
        temp = Path(temp)
        data = temp/"sample.json"
        def invoke(left, right, portable=None):
            data.write_text(json.dumps({key:base64.b64encode(v).decode() for key,v in [("before",left),("after",right)]}))
            return subprocess.run([cli,"run" if portable else "run-text",portable or HERE/"flow.loom","--input",data],capture_output=True,timeout=10)
        first = invoke(before,after)
        assert first.returncode==0, first.stderr
        outputs = json.loads(first.stdout)
        assert outputs["diff"] == {"width":5,"height":4,"total":20,"changed":2,"box":{"x":1,"y":0,"width":3,"height":3}}
        packed = base64.b64decode(outputs["mask_base64"],validate=True)
        assert gray_pixels(packed) == [[0,255,0,0,0],[0,0,0,0,0],[0,0,0,255,0],[0,0,0,0,0]]
        assert json.loads(invoke(after,before).stdout) == outputs
        identical = json.loads(invoke(before,before).stdout)
        assert identical["diff"]["box"] is None and identical["diff"]["changed"] == 0
        assert gray_pixels(base64.b64decode(identical["mask_base64"],validate=True)) == [[0]*5 for _ in range(4)]
        compiled = subprocess.check_output([cli,"compile-text",HERE/"flow.loom"],timeout=10)
        portable = temp/"portable.json"; portable.write_bytes(compiled)
        assert json.loads(invoke(before,after,portable).stdout) == outputs
        for bad in (after+b"trailing", rgba(4,4,[])):
            fail = invoke(before,bad)
            assert fail.returncode != 0 and not fail.stdout
        if "--sips" in sys.argv[2:]:
            mask = temp/"mask.png"; mask.write_bytes(packed)
            dimensions = subprocess.check_output(["/usr/bin/sips","-g","pixelWidth","-g","pixelHeight",mask],timeout=10,text=True)
            assert "pixelWidth: 5" in dimensions and "pixelHeight: 4" in dimensions
            print("sips accepted the 5 × 4 mask")
    print("PNG regression: exact two disjoint pixels, hidden RGB respected, text/portable parity")

if __name__ == "__main__":
    main()
