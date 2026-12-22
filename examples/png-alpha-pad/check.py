"""Independent PNG (zlib/struct) fixture and unfilter oracle."""
from base64 import b64encode,b64decode
import json
from pathlib import Path
from struct import pack,unpack
import subprocess
import sys
from tempfile import TemporaryDirectory
from zlib import crc32,compress,decompress

HERE=Path(__file__).resolve().parent
SIGNATURE=b"\x89PNG\r\n\x1a\n"
FIX16=[[(4701,11,33,0),(77,7,9,0),(7,16,8,1)],
       [(901,20,12,0),(11,9,31,32768),(1,65535,7,65535)]]
FIX8=[[(231,20,65,0),(52,53,54,1)],[(16,92,89,3),(44,0,99,128)]]
PALETTE=[(9,15,21,0),(13,17,22,1),(32,34,44,89)]


def chunk(kind, data):
    return pack(">I",len(data))+kind+data+pack(">I",crc32(kind+data))


def png(rows, bits, indexed=False):
    h,w=len(rows),len(rows[0])
    kind=3 if indexed else 6
    head=chunk(b"IHDR",pack(">IIBBBBB",w,h,bits,kind,0,0,0))
    if indexed:
        head+=chunk(b"PLTE",bytes(v for p in PALETTE for v in p[:3]))
        head+=chunk(b"tRNS",bytes(p[-1] for p in PALETTE))
        data=b"".join(b"\0"+bytes(row) for row in rows)
    else:
        fmt=">BBBB" if bits==8 else ">HHHH"
        data=b"".join(b"\0"+b"".join(pack(fmt,*p) for p in row) for row in rows)
    return SIGNATURE+head+chunk(b"IDAT",compress(data))+chunk(b"IEND",b"")


def wire(raw):
    return b64encode(raw).decode()


def straight16(raw):
    assert raw.startswith(SIGNATURE)
    content=raw[8:]
    payload=bytearray()
    while content:
        n=unpack(">I",content[:4])[0]
        kind,data=content[4:8],content[8:8+n]
        assert crc32(kind+data)==unpack(">I",content[8+n:12+n])[0]
        content=content[12+n:]
        if kind==b"IHDR":
            w,h,bits,color,codec,method,interlaced=unpack(">IIBBBBB",data)
            assert bits==16 and color in (2,6) and codec==method==interlaced==0
        elif kind==b"IDAT":
            payload.extend(data)
        elif kind==b"IEND":
            assert not data and not content
        else:
            raise AssertionError(f"unexpected output chunk {kind!r}")
    rgba=color==6
    stride_channels=8 if rgba else 6
    stride_pixels=stride_channels*w
    raw=decompress(payload)
    assert len(raw)==h*(1+stride_pixels)
    above=bytearray(stride_pixels)

    def paeth(a,b,c):
        predict=a+b-c
        return min((a,b,c),key=lambda x:abs(x-predict))

    rows=[]
    for y in range(h):
        offset=y*(1+stride_pixels)
        filter_type=raw[offset]
        buf=bytearray(raw[offset+1:offset+1+stride_pixels])
        assert 0<=filter_type<=4
        for i in range(stride_pixels):
            a,c=(buf[i-stride_channels],above[i-stride_channels]) if i>=stride_channels else (0,0)
            b=above[i]
            adj=(0,a,b,(a+b)//2,paeth(a,b,c))[filter_type]
            buf[i]=(buf[i]+adj)&255
        fmt=">HHHH" if rgba else ">HHH"
        row=[unpack(fmt,buf[i:i+stride_channels])+(() if rgba else (65535,))
             for i in range(0,stride_pixels,stride_channels)]
        rows.append(row)
        above=buf
    return rows


def oracle(rows, level, pads):
    w,h=len(rows[0]),len(rows)
    left,top,right,bottom=pads
    points=[(x,y) for y,row in enumerate(rows) for x,p in enumerate(row) if p[3]>=level]
    if points:
        x,y=map(min,zip(*points))
        x2,y2=map(max,zip(*points))
        bounds=dict(found=True,x=x,y=y,width=x2-x+1,height=y2-y+1)
    else:
        bounds=dict(found=False,x=0,y=0,width=0,height=0)
    padded=[[(0,0,0,0) for _ in range(w+left+right)] for _ in range(h+top+bottom)]
    for j,row in enumerate(rows,top):
        padded[j][left:left+w]=row
    return bounds,padded


def sample():
    return dict(data=wire(png(FIX16,16)),min_alpha_u16=32768,left=1,top=2,right=2,bottom=0)


def verify(binary,scratch):
    flow=HERE/"flow.loom"
    portable,inp=scratch/"portable.json",scratch/"input.json"

    def cli(*args,denied=False):
        c=subprocess.run([binary,*args],cwd=scratch,stdin=subprocess.DEVNULL,capture_output=True,timeout=20)
        if denied:
            assert c.returncode==1 and not c.stdout,"refusal emitted data"
        else:
            assert c.returncode==0 and not c.stderr,"unexpected native failure"
        return c.stdout

    portable.write_bytes(cli("compile-text",flow))
    saved=(HERE/"input.json").read_bytes().decode()
    assert json.loads(saved)==sample()
    assert json.loads((HERE/"workspace.json").read_bytes())==dict(
        format="atomloom.studio.workspace",version=1,formula=flow.read_bytes().decode(),inputs=saved)

    def run(data,denied=False):
        inp.write_text(json.dumps(data),encoding="utf8")
        a=cli("run-text",flow,"--input",inp,denied=denied)
        b=cli("run",portable,"--input",inp,denied=denied)
        assert a==b
        if not denied:
            return json.loads(a)

    indexed=[[0,1,2],[2,0,1]]
    as16=lambda rows:[[tuple(v*257 for v in p) for p in row] for row in rows]
    cases=[(png(FIX16,16),FIX16,a) for a in (1,2,32768,32769,65535)]
    cases += [(png(FIX8,8),as16(FIX8),a) for a in (257,258,32897)]
    cases += [(png(indexed,8,indexed=True),as16([[PALETTE[i] for i in row] for row in indexed]),a)
              for a in (257,22873,22874)]
    for raw,rows,level in cases:
        actual=run(dict(sample(),data=wire(raw),min_alpha_u16=level))
        bounds,padded=oracle(rows,level,(1,2,2,0))
        assert set(actual)=={"bounds","padded"} and actual["bounds"]==bounds
        p=b64decode(actual["padded"],validate=True)
        assert wire(p)==actual["padded"] and straight16(p)==padded

    raw=png(FIX16,16)
    for delta in (dict(data=wire(raw+b"tail")),dict(data=wire(raw[:-4])),dict(data=wire(raw)+"\n"),
                  dict(min_alpha_u16=0),dict(min_alpha_u16=65536),dict(left=-1),dict(right=2**63-1),
                  dict(right=2048),dict(left=1500,top=1500),dict(data=wire(b"x"*((256<<10)+1)))):
        run(dict(sample(),**delta),denied=True)


if __name__=="__main__":
    if sys.argv[1:]==["--oracle-only"]:
        assert straight16(png(FIX16,16))==FIX16
        assert sample()==json.loads((HERE/"input.json").read_bytes())
        print("Independent synthetic 16-bit PNG fixture and pixel oracle verified.")
    else:
        if len(sys.argv)!=2 or not Path(sys.argv[1]).is_absolute():
            raise SystemExit("usage: check.py /absolute/path/to/atomloom")
        with TemporaryDirectory(prefix="atomloom-png-alpha-") as scratch:
            verify(Path(sys.argv[1]),Path(scratch))
        print("Alpha bounds and transparent padding: 11 exact pixel cases, 10 dual no-output refusals.")
