"""Independent local attachment and synthetic warehouse worksheet oracle."""
import base64
import csv
import http.client
import io
import json
import os
from pathlib import Path
import re
import selectors
import subprocess
import sys
from tempfile import TemporaryDirectory
import xml.etree.ElementTree as ET
from zipfile import ZipFile

PIN = "58e2548f5f89dd32766275ca5c820cc4754773e325f7660da92a9a766e2c9dc3"
PATH = "/api/warehouse-report"
MIME = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
NS = "{http://schemas.openxmlformats.org/spreadsheetml/2006/main}"
SECRET = b"test-only-denied-payload"
SOURCE = [
    ("sku", "description", "quantity", "location"),
    ("00042", "Проверка, строка\nдва", "-9223372036854775808", "North"),
    ("005", "", "9223372036854775807", "South"),
]
EXPECTED = {
    "A1": "location", "B1": "sku", "C1": "quantity", "D1": "description",
    "A2": "North", "B2": "00042", "C2": "-9223372036854775808", "D2": "Проверка, строка\nдва",
    "A3": "South", "B3": "005", "C3": "9223372036854775807", "D3": "",
}


def doc(rows):
    text = io.StringIO(newline="")
    csv.writer(text, lineterminator="\r\n").writerows(rows)
    return json.dumps({"text": text.getvalue()}, ensure_ascii=False).encode()


def cli(binary, *args):
    run = subprocess.run([binary, *args], capture_output=True, timeout=10, check=True)
    assert not run.stderr
    return run.stdout


def request(port, body, *, method="POST", path=PATH, headers=None):
    client = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
    try:
        client.request(method, path, body, {"Content-Type": "application/json", **(headers or {})})
        r = client.getresponse()
        result = r.read((1 << 20)+1)
        return r.status, dict((k.lower(), v) for k, v in r.getheaders()), result
    finally:
        client.close()


def main(native, api, flow):
    bad = subprocess.run([api, "0"*64], capture_output=True, timeout=5)
    assert bad.returncode == 1 and not bad.stdout and bad.stderr == b"conflict\n"
    with TemporaryDirectory(prefix="xlsx-attachment-fixture-") as tmp:
        scratch = Path(tmp)
        inp = scratch / "input.json"
        inp.write_bytes(doc(SOURCE))
        portable = scratch / "portable.json"
        portable.write_bytes(cli(native, "compile-text", flow))
        assert json.loads(cli(native, "explain", portable))["hash"] == PIN
        stock = cli(native, "run-text", flow, "--input", inp)
        assert cli(native, "run", portable, "--input", inp) == stock
        native_result = json.loads(stock)
        expected = base64.b64decode(native_result["xlsx_base64"], validate=True)
        assert native_result["exported_rows"] == 2
        proc = subprocess.Popen([api, PIN], cwd=scratch, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        try:
            with selectors.DefaultSelector() as sel:
                sel.register(proc.stdout, selectors.EVENT_READ)
                assert sel.select(5), "no readiness"
                bound = json.loads(os.read(proc.stdout.fileno(), 512))
            assert set(bound) == {"addr"}
            assert re.fullmatch(r"127\.0\.0\.1:[1-9][0-9]{0,4}", bound["addr"])
            port = int(bound["addr"].split(":")[1])
            status, headers, result = request(port, inp.read_bytes(), headers={"Origin":"http://"+bound["addr"]})
            assert status == 200 and result == expected
            assert headers["content-type"] == MIME and headers["content-length"] == str(len(result))
            assert headers["content-disposition"] == 'attachment; filename="warehouse-report.xlsx"'
            assert headers["cache-control"] == "no-store" and headers["x-content-type-options"] == "nosniff"
            with ZipFile(io.BytesIO(result)) as z:
                assert z.testzip() is None
                worksheet = ET.fromstring(z.read("xl/worksheets/sheet1.xml"))
                observed = {}
                for c in worksheet.iter(NS + "c"):
                    assert c.get("t") == "inlineStr" and c.get("r") not in observed
                    observed[c.get("r")] = c.find(NS + "is/" + NS + "t").text or ""
                assert observed == EXPECTED
            for args, expected_status in [
                ({"method":"GET"},405), ({"path":PATH+"?"},404),
                ({"path":PATH+"?name=untrusted.xlsx"},404), ({"path":"/api/%77arehouse-report"},404),
                ({"headers":{"Host":"not-local.invalid"}},403),
                ({"headers":{"Origin":"http://not-local.invalid"}},403),
                ({"headers":{"Origin":""}},403),
                ({"headers":{"Sec-Fetch-Site":"cross-site"}},403),
                ({"headers":{"Content-Type":"text/plain"}},415),
                ({"headers":{"Content-Type":"application/json; charset=iso-8859-1"}},415),
                ({"headers":{"Content-Encoding":"gzip"}},415),
            ]:
                denied = request(port, inp.read_bytes(), **args)
                assert denied[0] == expected_status and "content-disposition" not in denied[1] and not denied[2].startswith(b"PK")
            for malformed, expected_status in [
                (b'{"text":"'+SECRET+b'","text":"duplicate"}',400),
                (b'{"text":"'+SECRET+b'","extra":1}',400),
                (b'{"text":9223372036854775807}',400),
                (b'{"text":"'+b"x"*(256 << 10)+b'"}',413),
                (doc([("sku","quantity","location","description"),(SECRET.decode(),"1","N","xx")]),422),
                (doc([SOURCE[0],(SECRET.decode(),"","9223372036854775808","N")]),422),
            ]:
                status, headers, result = request(port, malformed)
                assert status == expected_status and headers["content-type"].startswith("application/json")
                assert "content-disposition" not in headers and not result.startswith(b"PK") and SECRET not in result
            assert {x.name for x in scratch.iterdir()} == {"input.json","portable.json"}
        finally:
            proc.terminate()
            try:
                out, err = proc.communicate(timeout=6)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.communicate()
                raise
        assert proc.returncode == 0 and not out and not err
    print("Warehouse XLSX download: locked route, exact stock attachment bytes and independent typed ZIP/XML oracle.")


if __name__ == "__main__":
    if len(sys.argv) not in (3, 4):
        raise SystemExit("usage: check.py ATOMLOOM ATTACHMENT_API [WAREHOUSE_FLOW]")
    flow = Path(sys.argv[3]) if len(sys.argv)==4 else Path(__file__).resolve().parent.parent / "warehouse-csv-xlsx/flow.loom"
    main(*(Path(arg).resolve(strict=True) for arg in (*sys.argv[1:3], flow)))
