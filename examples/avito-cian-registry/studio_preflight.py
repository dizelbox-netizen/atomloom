"""Exercise the real localhost Studio binding without supplying listing records."""
import json
from pathlib import Path
import subprocess
import sys
from urllib.error import HTTPError
from urllib.request import ProxyHandler, Request, build_opener


def check(args, expected_fragment):
    binary = Path(sys.argv[1]).resolve(strict=True)
    proc = subprocess.Popen([binary, "studio", "--addr", "127.0.0.1:0", *args],
                            stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                            stderr=subprocess.PIPE, text=True)
    try:
        prefix = "AtomLoom Studio: "
        line = proc.stdout.readline().strip()
        assert line.startswith(prefix), line
        address = line.removeprefix(prefix)
        url, sep, fragment = address.partition("#")
        assert fragment == expected_fragment and bool(sep) == bool(expected_fragment), address
        assert url.startswith("http://127.0.0.1:")
        op = build_opener(ProxyHandler({}))
        html = op.open(url, timeout=5).read().decode("utf-8")
        assert "Авито + Циан" in html and "listing-sources-form" in html

        if expected_fragment:
            assert "house-kirov-prepared" in html
            return

        def post(payload, site="same-origin", mime="application/json"):
            headers = {"Content-Type": mime, "Sec-Fetch-Site": site}
            signing_origin = url.rstrip("/") if site == "same-origin" else "https://example.org"
            headers["Origin"] = signing_origin
            req = Request(url + "api/listing-sources", data=json.dumps(payload).encode(), headers=headers)
            try:
                with op.open(req, timeout=8) as response:
                    return response.status, json.loads(response.read())
            except HTTPError as error:
                return error.code, json.loads(error.read())

        status, described = post({"op": "describe"})
        assert status == 200, (status, described)
        assert described["scope"] == "Киров; квартиры; продажа"
        assert described["formula"] == Path(__file__).with_name("flow.loom").read_text(encoding="utf-8")
        assert "next_state" not in described and "output" not in described and "results" not in described
        status, refused = post({"op": "describe"}, site="cross-site")
        assert status == 403 and "formula" not in refused
        for payload in ({"op": "run"}, {"op": "run", "avito": "", "cian": ""},
                        {"op": "run_live", "avito": "", "cian": ""}):
            status, blocked = post(payload)
            assert status in (400, 422) and "next_state" not in blocked and "output" not in blocked
        assert post({"op": "describe"}, mime="text/plain")[0] == 415
        print("Studio Avito/Cian: exact native formula available; no-input and cross-site requests refused.")
    finally:
        proc.terminate()
        try:
            proc.wait(timeout=5)
        except subprocess.TimeoutExpired:
            proc.kill()
            proc.wait(timeout=5)


if __name__ == "__main__":
    check([], "")
    check(["--view", "houses-prepared"], "houses-prepared")
    print("Studio direct prepared view prints the actual loopback URL and makes no run request.")
