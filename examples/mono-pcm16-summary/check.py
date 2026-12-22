"""Independently author and re-read synthetic PCM16 using Python wave."""
import base64
import io
import json
from pathlib import Path
import struct
import subprocess
import sys
from tempfile import TemporaryDirectory
import wave

ROOT = Path(__file__).resolve().parent
FRAMES = (7, -32768, -32768, 32767, -14)


def wav(samples, rate=44100, channels=1):
    stream = io.BytesIO()
    with wave.open(stream, "wb") as writer:
        writer.setnchannels(channels)
        writer.setsampwidth(2)
        writer.setframerate(rate)
        writer.writeframes(struct.pack(f"<{len(samples)}h", *samples))
    return stream.getvalue()


def oracle(raw):
    with wave.open(io.BytesIO(raw), "rb") as reader:
        assert reader.getsampwidth() == 2 and reader.getnchannels() == 1
        rate, size = reader.getframerate(), reader.getnframes()
        values = struct.unpack(f"<{size}h", reader.readframes(size))
    return {"metrics": {
        "rate_hz": rate, "sample_count": size,
        "duration_seconds": {"numerator": size, "denominator": rate},
        "first_sample": values[0] if values else None, "last_sample": values[-1] if values else None,
        "min_sample": min(values, default=None), "max_sample": max(values, default=None),
        "peak_abs": max(map(abs, values), default=0), "sample_sum": sum(values),
        "negative_full_scale_count": values.count(-32768), "positive_full_scale_count": values.count(32767),
    }}


def input_values(raw):
    return {"data": base64.b64encode(raw).decode("ascii")}


def verify(cli):
    raw = wav(FRAMES)
    assert json.loads((ROOT / "input.json").read_bytes()) == input_values(raw)
    assert json.loads((ROOT / "expected.json").read_bytes()) == oracle(raw)
    with TemporaryDirectory(prefix="atomloom-mono-pcm16-summary-") as tmp:
        req = Path(tmp) / "input.json"
        spec, portable = ROOT / "flow.loom", ROOT / "flow.loom.json"

        def run(*args):
            return subprocess.run([cli, *args], cwd=tmp, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=10)

        compiled = run("compile-text", spec)
        assert compiled.returncode == 0 and compiled.stdout == portable.read_bytes(), compiled.stderr

        def compare(source, expected=None):
            req.write_text(json.dumps(input_values(source)), encoding="utf-8")
            text = run("run-text", spec, "--input", req)
            binary = run("run", portable, "--input", req)
            if expected is None:
                assert text.returncode == binary.returncode == 1 and not text.stdout and not binary.stdout
            else:
                assert text.returncode == binary.returncode == 0 and text.stdout == binary.stdout
                assert json.loads(text.stdout) == expected

        for fixture in [raw, wav((), rate=8000), wav((-32768,), rate=192000), wav((32767, 32767))]:
            compare(fixture, oracle(fixture))
        compare(wav((1, -32768), channels=2))
        compare(raw + b"X")
        compare(raw[:-1])

    print("Mono PCM16: Python wave round-trip oracle, signed endpoints, exact duration, stock text/portable parity.")


if __name__ == "__main__":
    if len(sys.argv) != 2 or not Path(sys.argv[1]).is_absolute():
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    verify(Path(sys.argv[1]).resolve(strict=True))
