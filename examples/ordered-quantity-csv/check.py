"""Check exact two-CSV report output against the independent Python oracle."""
from hashlib import sha256
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PINS = {
    "flow.loom": "bd11807d055ffa489e3ab41f3805ddf10aff7b677f0ce9ff9fd46202389cb749",
    "input.json": "1a592ccc3de1ea27433bf9e06f271f949c38004dec08ba1979e87d2aaed815e5",
    "workspace.json": "a91da5071d164acbd0ab5cd1d926476fc6d96f6bff84a5e0fd66b155dd1046b5",
    "expected.json": "f2e7a2aa2255dbace25252650a6d6fc9353e0104e600fbaaa57dd67f2814fea5",
    "supply.csv": "cf58a2691e31980ef2b4830b817d096abe3ed45056141f148da9450c3ad84d0c",
    "requests.csv": "a947b5998917f9aaa4af26a94aa38373075994a9339726e6e910e5f06bd4ffe6",
    "wrong-header.json": "932e692ba7ca0f5c5a8f6a818431512b4c07e7667d21c0185cf5e827f88382d8",
    "oracle.py": "cad719de0dc0e93d281def07c47b6f8cfc3e91e9c2b36dc78dd9fb6e604e4e27",
}


def decode(raw):
    def closed(pairs):
        obj = dict(pairs)
        assert len(obj) == len(pairs), "duplicate JSON member"
        return obj
    return json.loads(raw, object_pairs_hook=closed)


def verify(binary, scratch):
    exact = {}
    for name, digest in PINS.items():
        exact[name] = (HERE / name).read_bytes()
        assert sha256(exact[name]).hexdigest() == digest, name
    assert decode(exact["workspace.json"]) == dict(
        format="atomloom.studio.workspace", version=1,
        formula=exact["flow.loom"].decode("utf-8"), inputs=exact["input.json"].decode("utf-8"),
    )
    sample = decode(exact["input.json"])
    assert sample == {n+"_csv": exact[n+".csv"].decode("utf-8") for n in ("supply", "requests")}
    oracle = runpy.run_path(str(HERE / "oracle.py"))["oracle"]
    expected = decode(exact["expected.json"])
    assert oracle(sample) == expected
    flow, portable = HERE / "flow.loom", scratch / "portable.json"
    inputs = scratch / "input.json"

    def cli(*args, denied=False):
        proc = subprocess.run([binary, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                              capture_output=True, timeout=15)
        if denied:
            assert proc.returncode == 1 and not proc.stdout, "refusal must have no result"
        else:
            assert proc.returncode == 0 and not proc.stderr, "offline native check failed"
        return proc.stdout

    portable.write_bytes(cli("compile-text", flow))

    def check(data, denied=False):
        if denied:
            try:
                oracle(data)
            except (AssertionError, ValueError):
                pass
            else:
                raise AssertionError("independent oracle accepted negative case")
        inputs.write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")
        a = cli("run-text", flow, "--input", inputs, denied=denied)
        b = cli("run", portable, "--input", inputs, denied=denied)
        assert a == b, "text/portable bytes differ"
        if not denied:
            result = decode(a)
            assert result == oracle(data)
            return result
        return None

    assert check(sample) == expected
    assert len(expected["matches"]) == 5 and len(expected["supply_remaining"]) == len(expected["requests_remaining"]) == 2
    assert expected["matches"][0] == dict(key="A", demand_id="0001", supply_id="001", quantity=3)

    def reverse_rows(text):
        lines = text.splitlines(keepends=True)  # Frozen fixture has no quoted multiline cells.
        return "".join(lines[:1] + lines[:0:-1])

    reordered = check({k: reverse_rows(v) for k, v in sample.items()})
    assert reordered != expected
    header = "id,key,quantity\n"
    assert check(dict(supply_csv=header, requests_csv=header)) == {
        "matches": [], "supply_remaining": [], "requests_remaining": []}
    assert len(check(dict(sample, supply_csv=header))["requests_remaining"]) == 5

    check(decode(exact["wrong-header.json"]), denied=True)
    check(dict(sample, requests_csv=sample["requests_csv"]+"0099,A,2.5\n"), denied=True)
    check(dict(sample, requests_csv=sample["requests_csv"]+"0099,A,9223372036854775808\n"), denied=True)
    check(dict(sample, supply_csv=sample["supply_csv"]+"001,A,1\n"), denied=True)


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-ordered-quantity-csv-") as folder:
        verify(Path(sys.argv[1]), Path(folder))
    print("Ordered quantity CSV: exact parity for four scenarios and four no-output refusals.")
