"""Verify the dedicated preview only uses explicitly pinned local PNG bytes."""
from hashlib import sha256
from pathlib import Path
import re
import subprocess
import sys
import tempfile
from urllib.request import ProxyHandler, build_opener

cli=Path(sys.argv[1]).resolve(strict=True)
fixtures=Path(__file__).resolve().parent
bundle=fixtures/"bundle.json"
pin=(fixtures/"bundle.sha256").read_text(encoding="ascii").strip()
assert sha256(bundle.read_bytes()).hexdigest()==pin

with tempfile.TemporaryDirectory(prefix="atomloom-photo-bundle-") as tmp:
    root=Path(tmp)
    store=root/"store"
    subprocess.run([cli,"property-import","--store",store,"--scan",fixtures/"scan.json"],
                   check=True,capture_output=True,timeout=15)
    before=(store/"state.json").read_bytes()
    prefix=[cli,"property-photo-preview","--store",store,"--bundle"]
    changed=root/"changed.json"
    changed.write_bytes(bundle.read_bytes()+b" ")
    refused=subprocess.run([*prefix,changed,pin,"--addr","127.0.0.1:0"],capture_output=True,timeout=15)
    assert refused.returncode==1 and not refused.stdout
    p=subprocess.Popen([*prefix,bundle,pin,"--addr","127.0.0.1:0"],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
    try:
        m=re.fullmatch(r"AtomLoom Property Photos: (http://127\.0\.0\.1:[0-9]+/)\n",p.stdout.readline())
        assert m
        with build_opener(ProxyHandler({})).open(m[1],timeout=8) as response:
            page=response.read(512*1024).decode("utf-8")
            csp=response.headers["Content-Security-Policy"]
            assert "default-src 'none'" in csp and "img-src data:" in csp
        assert page.count("<img src=")==1 and page.count("data:image/png;base64,")==1
        assert page.count("Локальное фото отсутствует")==2
        assert "9007199254740993" in page and "&lt;img src=x&gt;" in page
        assert "<a " not in page and "<script" not in page and "https://" not in page
        assert (store/"state.json").read_bytes()==before
    finally:
        if p.poll() is None:
            p.terminate()
            try:p.wait(timeout=4)
            except subprocess.TimeoutExpired:p.kill();p.wait()

print("Pinned local photo view: one exact image, two placeholders, no external links or registry writes.")
