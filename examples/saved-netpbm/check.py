"""Confirm exact Netpbm↔PNG pixels through text+portable AtomLoom and FFmpeg."""
import argparse
import base64
import json
from pathlib import Path
from tempfile import TemporaryDirectory
import runpy
import subprocess


HERE = Path(__file__).resolve().parent


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli", type=Path)
    p.add_argument("ffmpeg", type=Path)
    args = p.parse_args()
    cli, binary = args.cli.resolve(strict=True), args.ffmpeg.resolve(strict=True)
    harness = runpy.run_path(str(HERE / "capture.py"))
    all_cases = json.loads((HERE / "fixtures.json").read_bytes())
    assert all_cases == list(harness["cases"](binary))
    total = 0

    def invoke(*opts):
        cp = subprocess.run([cli, *opts], capture_output=True, check=True, timeout=10)
        assert not cp.stderr, cp.stderr
        return cp.stdout

    with TemporaryDirectory(prefix="atomloom-netpbm-check-") as tmp:
        flow, portable, inputs = HERE / "flow.loom", Path(tmp) / "flow.json", Path(tmp) / "input.json"
        portable.write_bytes(invoke("compile-text", flow))
        for case in all_cases:
            inputs.write_text(json.dumps({"data":case["data"]}), encoding="utf-8")
            out = invoke("run-text", flow, "--input", inputs)
            assert out == invoke("run", portable, "--input", inputs)
            attrs = json.loads(out)["image"]
            assert attrs.keys() == {"source_format","sample_bits","width","height","png_base64"}
            assert attrs["source_format"] == case["format"] and attrs["sample_bits"] == case["sample_bits"]
            assert attrs["width"] == 3 and attrs["height"] == 2
            png = base64.b64decode(attrs["png_base64"], validate=True)
            assert png[:8] == b"\x89PNG\r\n\x1a\n"
            assert png[24:26] == bytes([case["sample_bits"], 0 if case["format"] == "pgm" else 2])
            raw = harness["ffmpeg"](binary, png, "-f", "image2pipe", "-c:v", "png", "-i", "pipe:0",
                                    "-frames:v", "1", "-pix_fmt", case["pixel_format"],
                                    "-f", "rawvideo", "pipe:1")
            assert raw.hex() == case["raw_hex"]
            total += len(raw) // (case["sample_bits"] // 8)
        assert json.loads((HERE / "input.json").read_bytes())["data"] == all_cases[-1]["data"]
    print(f"FFmpeg generated all 4 profile variants and confirmed all {total} exact channel samples.")


if __name__ == "__main__":
    main()
