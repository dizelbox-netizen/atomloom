"""Offline comparison of two saved observations of the same qualified ID."""
import base64
from copy import deepcopy
from hashlib import sha256
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PLAN = "b82e744752af78a21cd3b40d1913a9c1cfa25440eb0ac30b6f09daaf72df0879"
PARENT = "5301d457836cbc31d4511aff2ed94cf0fe3ef487cfa52c1968882564a544fa45"
PREFIX = "afb768bd19cea9fe8df714d47ca42116787329cdc6700e2a8be1eb3eeedefc73"


def pin(data):
    return sha256(data).hexdigest()


def check(cli, examples, root):
    example = examples / "kirov-current-photo-pair"
    derive = runpy.run_path(str(example / "derive.py"))["derive"]
    parent = derive(examples / "kirov-saved-jpeg-binding" / "flow.loom")
    assert pin(parent.encode()) == PARENT and parent.count("\nentry {\n") == 1
    prefix = parent.split("\nentry {\n")[0].encode()
    assert pin(prefix) == PREFIX
    flow, workspace = HERE / "flow.loom", HERE / "workspace.json"
    assert flow.read_bytes() == prefix + b"\n" + (HERE / "entry.loom.inc").read_bytes()
    sample = (HERE / "input.json").read_bytes()
    fixture = json.loads(sample)
    wrap = json.loads(workspace.read_bytes())
    assert wrap == dict(format="atomloom.studio.workspace", version=1,
                        formula=flow.read_bytes().decode(), inputs=sample.decode())
    capture_raw = (example / "capture.json").read_bytes()
    assert pin(capture_raw) == "1864807d6f5abfb340d45b399e5dd597fb43d597bb2ee7e092444f5a13af617b"
    assert pin(sample) == "8384f38dc06f0e9deb968aec17c87b52651b5fa1862663d107506175de8d361b"
    capture = json.loads(capture_raw)
    assert fixture["before_cards"] == [capture["cards"][1]]
    assert fixture["after_cards"] == [dict(capture["cards"][1],
        html=capture["cards"][1]["html"].replace('"price": 2890001', '"price": 2810002'))]
    color = (example / "synthetic-color.jpg").read_bytes()
    gray = (example / "synthetic-gray.jpg").read_bytes()
    comment = color[:2] + bytes.fromhex("fffe0005") + b"AL!" + color[2:]
    assert base64.b64decode(fixture["before_jpeg"], validate=True) == color
    assert base64.b64decode(fixture["after_jpeg"], validate=True) == comment
    assert color != gray and color != comment

    def run(*args, denied=False):
        p = subprocess.run([cli, *args], cwd=root, stdin=subprocess.DEVNULL,
                           capture_output=True, timeout=15)
        if denied:
            assert p.returncode == 1 and not p.stdout
        else:
            assert p.returncode == 0 and not p.stderr, p.stderr
            return p.stdout

    assert json.loads(run("contract-text", flow))["plan_hash"] == PLAN
    portable = root / "portable.json"
    portable.write_bytes(run("compile-text", flow))
    original = run("run-workspace", workspace, "--expect-plan", PLAN,
                   "--expect-workspace", pin(workspace.read_bytes()))
    expected = {"listing_and_prices": [
        {"listing_id": "mirkvartir:00000000000000000061", "source": "mirkvartir",
         "before_price_rub": 2890001, "after_price_rub": 2810002}],
        "price_changed": True, "same_prepared_png_bytes": True, "same_supplied_jpeg_bytes": False}
    assert json.loads(original) == expected

    case = root / "case.json"
    def run_case(value, *, denied=False):
        case.write_text(json.dumps(value, ensure_ascii=False), encoding="utf-8")
        text = run("run-text", flow, "--input", case, denied=denied)
        assert run("run", portable, "--input", case, denied=denied) == text
        return text

    assert run_case(fixture) == original
    picture = dict(fixture, after_jpeg=base64.b64encode(gray).decode("ascii"))
    assert json.loads(run_case(picture)) == dict(expected, same_prepared_png_bytes=False)
    unchanged = dict(fixture, after_cards=fixture["before_cards"], after_jpeg=fixture["before_jpeg"])
    unchanged_prices = [dict(expected["listing_and_prices"][0], after_price_rub=2890001)]
    assert json.loads(run_case(unchanged)) == dict(expected, listing_and_prices=unchanged_prices,
        price_changed=False, same_supplied_jpeg_bytes=True)
    swapped = dict(fixture, before_cards=fixture["after_cards"], after_cards=fixture["before_cards"],
                   before_jpeg=fixture["after_jpeg"], after_jpeg=fixture["before_jpeg"])
    switched = [dict(expected["listing_and_prices"][0], before_price_rub=2810002, after_price_rub=2890001)]
    assert json.loads(run_case(swapped)) == dict(expected, listing_and_prices=switched)
    for invalid in (
        dict(fixture, listing_id="mirkvartir:00000000000000000062"),
        dict(fixture, after_cards=[]),
        dict(fixture, after_cards=[capture["cards"][0]]),
        dict(fixture, after_cards=[capture["cards"][1], capture["cards"][1]]),
        dict(fixture, polygon=[{"lon_e6": 0, "lat_e6": 0}, {"lon_e6": 0, "lat_e6": 1000},
                               {"lon_e6": 1000, "lat_e6": 0}]),
        dict(fixture, listing_id="00000000000000000061"),
        dict(fixture, after_jpeg=base64.b64encode(color + b"x").decode("ascii")),
    ):
        run_case(deepcopy(invalid), denied=True)


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("usage: check.py TRUSTED_ATOMLOOM EXAMPLES_DIRECTORY")
    binary, examples = (Path(arg).resolve(strict=True) for arg in sys.argv[1:])
    with TemporaryDirectory(prefix="atomloom-same-id-photo-") as scratch:
        check(binary, examples, Path(scratch))
    print("Same saved listing: exact price and independent JPEG/PNG comparisons; bad captures refused.")
