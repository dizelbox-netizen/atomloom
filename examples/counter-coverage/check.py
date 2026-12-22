"""Stock text/portable parity, independent exact output and no partial refusal."""
from hashlib import sha256
import json
from pathlib import Path
import runpy
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent
PINS = {
    "flow.loom": "b525380d733a99a3c51189ed37e1c2276204d8711fd8003f1f016991e2676029",
    "input.json": "ebfe7eb3f079414a5158ef2d13acc408d6c8574c2a671588a4712d592f3a663c",
    "expected.json": "b1da2c50b2ba941ae121ed5ba2100c7793b109f3632b923b3b3841c1beea4b06",
    "oracle.py": "63e14d43707b114c3ea77b6a186ee0d2c83f2ae1db80b1ca10020493763cc6c8",
    "workspace.json": "7afa6dc39fc0df9ef888b87ca2272da502536df988f7a58e08d5bcb9a132764e",
}


def decode(raw):
    def object_pairs(pairs):
        out = dict(pairs)
        assert len(out) == len(pairs), "duplicate JSON key"
        return out
    return json.loads(raw, object_pairs_hook=object_pairs)


def witness(binary, scratch):
    exact = {name: (HERE / name).read_bytes() for name in PINS}
    for name, content in exact.items():
        assert sha256(content).hexdigest() == PINS[name], name
    assert decode(exact["workspace.json"]) == dict(
        format="atomloom.studio.workspace", version=1, formula=exact["flow.loom"].decode(),
        inputs=exact["input.json"].decode(),
    )
    o = runpy.run_path(str(HERE / "oracle.py"))
    main, signed, overflow = [o[k] for k in ("MAIN", "SIGNED", "OVERFLOW")]
    reference, row = o["reference"], o["sample"]
    assert decode(exact["input.json"]) == main
    assert decode(exact["expected.json"]) == reference(main)
    try:
        reference(overflow)
    except OverflowError:
        pass
    else:
        raise AssertionError("missing overflow in fixture")

    flow, portable, inputs = HERE / "flow.loom", scratch / "portable.json", scratch / "inputs.json"

    def cli(*args, denied=False):
        p = subprocess.run([binary,*args], cwd=scratch, stdin=subprocess.DEVNULL,
                           stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=15)
        if denied:
            assert p.returncode == 1 and not p.stdout, "expected refusal without result"
        else:
            assert p.returncode == 0 and not p.stderr, "stock command failed"
        return p.stdout

    portable.write_bytes(cli("compile-text", flow))

    def execute(data, denied=False):
        inputs.write_text(json.dumps(data), encoding="utf-8")
        a = cli("run-text", flow, "--input", inputs, denied=denied)
        b = cli("run", portable, "--input", inputs, denied=denied)
        assert a == b
        if not denied:
            assert decode(a) == reference(data)

    alternate = dict(main, samples=[main["samples"][1], main["samples"][0], *main["samples"][2:]])
    for data in (main, alternate, signed, dict(samples=[],max_gap=1)):
        execute(data)
    for invalid in (
        overflow,
        dict(main,max_gap=0),
        dict(main,samples=main["samples"]+[row("pump-A",10,0,82)]),
        dict(main,samples=main["samples"]+[row("pump-A",10,0,True)]),
        dict(main,samples=main["samples"]+[dict(row("pump-A",10,0,84),extra=0)]),
    ):
        execute(invalid, denied=True)


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-counter-coverage-") as folder:
        witness(Path(sys.argv[1]), Path(folder))
    print("Counter coverage: 4 exact text/portable cases, 5 dual no-output refusals.")
