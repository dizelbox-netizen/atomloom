"""Check a real FFmpeg-written synthetic PCM16 without playing audio."""
import argparse
import base64
from hashlib import sha256
import io
from itertools import groupby
import json
from pathlib import Path
import struct
import subprocess
from tempfile import TemporaryDirectory
import wave

HERE=Path(__file__).resolve().parent
WAV_SHA="fcd3f309cef4c6cf5290e22f5999cca1512950b6add79a19211acfef077edf26"


def read_pcm(raw):
    with wave.open(io.BytesIO(raw)) as reader:
        assert reader.getsampwidth()==2 and reader.getcomptype()=="NONE"
        ch=reader.getnchannels()
        rate=reader.getframerate()
        data=reader.readframes(reader.getnframes())
    return ch,rate,list(struct.iter_unpack("<"+"h"*ch,data))


def oracle(raw, threshold, minimum):
    ch,rate,frames=read_pcm(raw)
    groups=groupby(enumerate(frames),key=lambda item: max(map(abs,item[1]))<=threshold)
    runs=[]
    for quiet, members in groups:
        group=list(members)
        if quiet and len(group)>=minimum:
            runs.append({"start_frame":group[0][0],"end_frame":group[-1][0]+1,
                         "peak_abs":max(abs(x) for _,f in group for x in f)})
    return {"format":{"bits_per_sample":16,"channels":ch,"frames":len(frames),"rate_hz":rate},"runs":runs}


def main():
    p=argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli",type=Path)
    p.add_argument("--ffmpeg",type=Path)
    opts=p.parse_args()
    cli=opts.cli.resolve(strict=True)
    flow=HERE/"flow.loom"
    sample=json.loads((HERE/"input.json").read_bytes())
    wav=base64.b64decode(sample["data"],validate=True)
    assert sha256(wav).hexdigest()==WAV_SHA
    samples=[tuple(f) for f in json.loads((HERE/"samples.json").read_bytes())]
    assert read_pcm(wav)==(2,8000,samples)
    def call(*args,error=None):
        result=subprocess.run([cli,*args],capture_output=True,timeout=10)
        if error:
            assert result.returncode and not result.stdout and json.loads(result.stderr)["code"]==error
            return
        assert result.returncode==0 and not result.stderr,result.stderr
        return result.stdout
    with TemporaryDirectory(prefix="atomloom-pcm16-quiet-") as td:
        tmp=Path(td)
        portable,inp=tmp/"flow.json",tmp/"input.json"
        portable.write_bytes(call("compile-text",flow))
        assert json.loads(call("contract-text",flow))==json.loads(call("contract",portable))
        def both(other,error=None):
            inp.write_text(json.dumps(other),encoding="utf-8")
            a=call("run-text",flow,"--input",inp,error=error)
            b=call("run",portable,"--input",inp,error=error)
            assert a==b
            return None if error else json.loads(a)
        expected=both(sample)
        assert expected==oracle(wav,4,2)==json.loads((HERE/"expected.json").read_bytes())
        assert both({**sample,"threshold_abs":32768,"min_frames":1})==oracle(wav,32768,1)
        assert both({**sample,"threshold_abs":0,"min_frames":2})==oracle(wav,0,2)
        both({**sample,"threshold_abs":32769},error="invalid_input")
        both({**sample,"min_frames":0},error="invalid_input")
        both({**sample,"data":base64.b64encode(wav[:-1]).decode()},error="invalid_input")
        run=expected["runs"][1]
        lo,hi=run["start_frame"],run["end_frame"]
        inp.write_text(json.dumps({"data":sample["data"],"start_frame":lo,"end_frame":hi}),encoding="utf-8")
        extracted=json.loads(call("run-text",HERE/"clip.loom","--input",inp))["excerpt"]
        decoded=base64.b64decode(extracted,validate=True)
        assert read_pcm(decoded)==(2,8000,samples[lo:hi])
        assert decoded[44:]==wav[44+4*lo:44+4*hi]
        if opts.ffmpeg:
            path=tmp/"new.wav"
            argv=[opts.ffmpeg.resolve(strict=True),"-hide_banner","-loglevel","error",
                  "-f","s16le","-ar","8000","-ac","2","-i","pipe:0","-fflags","+bitexact","-flags:a","+bitexact",
                  "-map_metadata","-1","-c:a","pcm_s16le",path]
            subprocess.run(argv,input=b"".join(struct.pack("<hh",*f) for f in samples),
                           capture_output=True,check=True,timeout=15)
            fresh=path.read_bytes()
            assert read_pcm(fresh)==(2,8000,samples)
            assert both({**sample,"data":base64.b64encode(fresh).decode()})==expected
    print("Saved FFmpeg PCM16: exact mono/stereo sample policy, frame intervals and byte-identical clipped samples.")

if __name__=="__main__":
    main()
