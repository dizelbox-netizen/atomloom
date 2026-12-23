"""Independent synthetic format-header fixtures, no execution or media decoding."""
import base64,hashlib,json,struct,subprocess,sys,tempfile,zlib
from pathlib import Path
cli=Path(sys.argv[1]).resolve()
assert hashlib.sha256(cli.read_bytes()).hexdigest()==sys.argv[2]
here=Path(__file__).resolve().parent
with tempfile.TemporaryDirectory(prefix="metadata-audit-proof-") as d:
    d=Path(d)
    def call(*args):return subprocess.run([str(cli),*map(str,args)],capture_output=True,timeout=15)
    def check(text,raw,want=None,reject=False):
        p=d/"flow.loom";p.write_text(text,encoding="utf8")
        j=d/"flow.json";c=call("compile-text",p);assert c.returncode==0 and not c.stderr,c.stderr;j.write_bytes(c.stdout)
        i=d/"input.json";i.write_text(json.dumps({"data":base64.b64encode(raw).decode()}),encoding="utf8")
        a,b=call("run-text",p,"--input",i),call("run",j,"--input",i)
        if reject:assert a.returncode and b.returncode and not a.stdout and not b.stdout and a.stderr==b.stderr
        else:assert a.returncode==b.returncode==0 and not a.stderr and not b.stderr and a.stdout==b.stdout and json.loads(a.stdout)==want,(a.stdout,a.stderr,b.stderr)
    def atom(name,raw,want=None,reject=False):
        check(f"loom 1;\nformula saved;\ninput data: string;\nlet v = {name}@1.0.0(data=$inputs.data);\noutput value=$steps.v;\n",raw,{"value":want},reject)
    packed=(48000<<44)|(1<<41)|(23<<36)|12345
    stream=struct.pack(">HH",16,512)+bytes(6)+struct.pack(">Q",packed)+bytes(16)
    flac=b"fLaC"+bytes([0,0,0,34])+stream+bytes([129,0,0,2])+b"\0\0"+b"remaining"
    atom("audio.inspect_flac_metadata",flac,dict(streaminfo=dict(min_block_samples=16,max_block_samples=512,min_frame_bytes=0,max_frame_bytes=0,sample_rate=48000,channels=2,bits_per_sample=24,total_samples=12345),blocks=[dict(type=0,offset=4,bytes=34,last=False),dict(type=1,offset=42,bytes=2,last=True)],remaining_bytes=9))
    atom("audio.inspect_flac_metadata",flac[:43],reject=True)
    id3=b"ID3\x04\0\0\0\0\0\x0c"+b"TIT2\0\0\0\x01\0\0X\0"+b"audio"
    atom("audio.inspect_id3v2_frames",id3,dict(major=4,tag_bytes=12,padding_bytes=1,remaining_bytes=5,frames=[dict(id="TIT2",offset=10,bytes=1)]))
    atom("audio.inspect_id3v2_frames",id3[:5]+b"\x80"+id3[6:],reject=True)
    tiff=b"MM"+struct.pack(">HIHHHIII",42,8,1,282,5,1,26,0)+struct.pack(">II",72,1)
    check((here/"tiff.loom").read_text(),tiff,dict(report=dict(endian="big",ifds=[dict(offset=8,fields=[dict(tag=282,type=5,count=1,bytes=8,value_offset=26)])])))
    check((here/"tiff.loom").read_text(),tiff[:-1],reject=True)
    midi=b"MThd"+struct.pack(">IHHH",6,1,2,0xe728)+b"MTrk"+struct.pack(">I",4)+b"\0\xff\x2f\0"+b"MTrk"+struct.pack(">I",4)+b"\0\xff\x2f\0"
    check((here/"midi.loom").read_text(),midi,dict(report=dict(format=1,timing=dict(kind="smpte",frame_code=-25,ticks_per_frame=40),tracks=[dict(ordinal=0,offset=14,bytes=4),dict(ordinal=1,offset=26,bytes=4)])))
    check((here/"midi.loom").read_text(),midi+b"x",reject=True)
    psd=b"8BPS"+struct.pack(">H",1)+bytes(6)+struct.pack(">HIIHH",3,2,3,8,3)+struct.pack(">I",2)+b"aa"+struct.pack(">I",0)+struct.pack(">I",0)+struct.pack(">H",0)+b"xyz"
    atom("image.inspect_psd_sections",psd,dict(width=3,height=2,channels=3,depth=8,color_mode=3,compression=0,sections=[dict(section="color_mode_data",offset=30,bytes=2),dict(section="image_resources",offset=36,bytes=0),dict(section="layer_mask_info",offset=40,bytes=0),dict(section="image_data",offset=42,bytes=3)]))
    atom("image.inspect_psd_sections",psd[:28],reject=True)
    next_header=b"header";packed=struct.pack("<QQI",2,len(next_header),zlib.crc32(next_header));seven=b"7z\xbc\xaf\x27\x1c\0\x04"+struct.pack("<I",zlib.crc32(packed))+packed+b"xx"+next_header
    atom("archive.inspect_7z_start_header",seven,dict(version_minor=4,next_header_offset=34,next_header_bytes=6,start_header_crc32=zlib.crc32(packed),next_header_crc32=zlib.crc32(next_header)))
    atom("archive.inspect_7z_start_header",seven[:-1]+b"X",reject=True)
print("PASS 6 exact and 6 refusals both DSL forms")
