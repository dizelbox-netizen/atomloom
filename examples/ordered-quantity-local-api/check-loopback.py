"""Optional owned loopback witness for the exact synthetic ordered allocation."""
from hashlib import sha256
from http.client import HTTPConnection
import json
from pathlib import Path
import re
import runpy
import selectors
import subprocess
import sys
from tempfile import TemporaryDirectory

def pin(p, expected):
    assert sha256(p.read_bytes()).hexdigest() == expected

def check(binary, examples, root):
    api=examples/"ordered-quantity-local-api"
    fixture=examples/"ordered-quantity-csv"
    app,lock=root/"app.json",root/"app.lock.json"
    app.write_bytes((api/app.name).read_bytes())
    lock.write_bytes((api/lock.name).read_bytes())
    pin(app,"01c48475a69790c41761edcd6cc43b3faf7db172063cecd874842392317b8b5e")
    pin(lock,"f52ac98a2cea5b42572e8416a80a4180ee6f6867c3eba3a637e438800ebd7f54")
    f=json.loads((fixture/"input.json").read_bytes())
    expected=runpy.run_path(str(fixture/"oracle.py"))["oracle"](f)
    assert expected==json.loads((fixture/"expected.json").read_bytes())
    serve=lambda manifest:[binary,"serve",manifest,"--lock",lock,"--addr","127.0.0.1:0","--announce-address"]
    modified=json.loads(app.read_bytes())
    modified["routes"][0]["response_object"]["fields"]["matches"]["max_items"]=254
    changed=root/"changed.json"
    changed.write_text(json.dumps(modified),encoding="utf-8")
    refusal=subprocess.run(serve(changed),cwd=root,stdin=subprocess.DEVNULL,capture_output=True,timeout=6)
    assert refusal.returncode==1 and not refusal.stdout and json.loads(refusal.stderr)["code"]=="conflict"
    state={p.name:p.read_bytes() for p in root.iterdir()}

    with subprocess.Popen(serve(app),cwd=root,stdin=subprocess.DEVNULL,stdout=subprocess.PIPE,
                          stderr=subprocess.PIPE) as server:
        try:
            with selectors.DefaultSelector() as selector:
                selector.register(server.stdout,selectors.EVENT_READ)
                assert selector.select(6),"owned listener might not have started"
                line=server.stdout.readline(512)
            address=json.loads(line)["address"]
            assert re.fullmatch(r"127\.0\.0\.1:[1-9][0-9]{0,4}",address)
            port=int(address.rsplit(":",1)[1])
            assert 0<port<=65535 and port!=7071

            def send(method,path,data):
                body=json.dumps(data,ensure_ascii=False).encode() if data is not None else None
                conn=HTTPConnection("127.0.0.1",port,timeout=5)
                try:
                    conn.request(method,path,body,{"Content-Type":"application/json"})
                    response=conn.getresponse()
                    raw=response.read(8193)
                    assert len(raw)<=8192
                    return response.status,response.getheader("Content-Type"),raw
                finally:
                    conn.close()

            code,content,raw=send("POST","/api/run",f)
            assert code==200 and content.split(";")[0]=="application/json" and json.loads(raw)==expected
            assert [len(expected[k]) for k in ("matches","supply_remaining","requests_remaining")]==[5,2,2]
            for method,path,data,wanted in (
                ("GET","/api/run",None,405),
                ("POST","/api/other",f,404),
                ("POST","/api/run",dict(f,extra="synthetic-private-marker"),422),
                ("POST","/api/run",dict(f,supply_csv=[]),422),
                ("POST","/api/run",dict(f,requests_csv="id,quantity,key\nsynthetic-private-marker,1,A\n"),422),
            ):
                status,_,raw=send(method,path,data)
                assert status==wanted,(method,path,status)
                assert all(k not in raw for k in (b'"matches"',b'"supply_remaining"',b'"requests_remaining"',
                                                  b'"report"',b"synthetic-private-marker",b'"0001"'))
        finally:
            if server.poll() is None:
                server.terminate()
            try:
                out,err=server.communicate(timeout=6)
            except subprocess.TimeoutExpired:
                server.kill()
                server.communicate()
                raise
        assert server.returncode==0 and not out and not err
    assert {p.name:p.read_bytes() for p in root.iterdir()}==state
    print("HTTP bare exact allocation; stale lock refused startup; invalid requests yielded no output; clean owned shutdown.")

if __name__=="__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check-loopback.py TRUSTED_ATOMLOOM")
    binary = Path(sys.argv[1]).resolve(strict=True)
    examples = Path(__file__).resolve().parent.parent
    with TemporaryDirectory(prefix="ordered-quantity-http-") as tmp:
        check(binary,examples,Path(tmp))
