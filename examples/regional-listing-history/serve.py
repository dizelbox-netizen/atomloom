"""Show current persisted synthetic state through a loopback-only view."""
from hashlib import sha256
from pathlib import Path
import re
import subprocess
import sys
import tempfile
from urllib.error import HTTPError
from urllib.request import ProxyHandler, Request, build_opener

cli = Path(sys.argv[1]).resolve(strict=True)
fixtures = Path(__file__).resolve().parent
board = fixtures.parent / "regional-listings-board"
app, lock = board / "app.json", board / "app.lock.json"
pin = sha256(lock.read_bytes()).hexdigest()

with tempfile.TemporaryDirectory(prefix="atomloom-current-board-") as tmp:
    store = Path(tmp) / "registry"
    serve = (cli,"property-serve","--store",store,"--app",app,"--lock",lock,pin,"--addr")
    refused = subprocess.run([*serve,"0.0.0.0:0"],capture_output=True,timeout=15)
    assert refused.returncode == 1 and not refused.stdout
    with_store = (cli,"property-import","--store",store,"--scan")
    subprocess.run([*with_store,fixtures/"scan-1.json"],capture_output=True,check=True,timeout=15)
    p=subprocess.Popen([*serve,"127.0.0.1:0"],stdout=subprocess.PIPE,stderr=subprocess.PIPE,text=True)
    try:
        ready = p.stdout.readline()
        m = re.fullmatch(r"AtomLoom Property: (http://127\.0\.0\.1:[0-9]+/)\n",ready)
        assert m, ready
        url=m[1]
        browser=build_opener(ProxyHandler({}))
        def get():
            with browser.open(url, timeout=8) as response:
                assert response.status==200 and response.headers["Cache-Control"]=="no-store"
                csp=response.headers["Content-Security-Policy"]
                assert "default-src 'none'" in csp and "sandbox" in csp
                return response.read(200000).decode("utf-8")
        first=get()
        assert "Киров, квартира А" in first and "Киров, квартира Б" in first and "sold_confirmed" not in first
        for idx in (2,3,4,5):
            subprocess.run([*with_store,fixtures/f"scan-{idx}.json"],capture_output=True,check=True,timeout=15)
            if idx==3:
                assert "missing" in get() and "sold_confirmed" not in get()
        state=(store/"state.json").read_bytes()
        current=get()
        assert "sold_confirmed" in current and "515000000" in current and "Студия «Север»" not in current
        for request, status in (
            (Request(url+"?"),404), (Request(url+"report"),404),
            (Request(url,method="POST",data=b"{}"),405),
            (Request(url,headers={"Origin":"https://untrusted.example.invalid"}),403),
        ):
            try: browser.open(request,timeout=8)
            except HTTPError as e: assert e.code==status, e
            else: raise AssertionError("unwanted route or authority accepted")
        assert (store/"state.json").read_bytes()==state
    finally:
        if p.poll() is None:
            p.terminate()
            try:p.wait(timeout=4)
            except subprocess.TimeoutExpired:p.kill();p.wait()

print("Current registry browser view: refreshed committed data, missing vs sold, loopback/GET only and no state writes.")
