"""Check stock frame clipping using Python's installed standard WAV reader/writer."""
from base64 import b64decode, b64encode
from io import BytesIO
import json
from pathlib import Path
import struct
import subprocess
import sys
from tempfile import TemporaryDirectory
import wave

HERE = Path(__file__).resolve().parent
SAMPLES = {
    1: ((-32768,), (-150,), (0,), (32767,), (-2,)),
    2: ((-32768, 32767), (-150, 150), (0, -1), (32767, -32768), (-2, 5)),
}


def pcm(frames, channels, rate):
    raw = BytesIO()
    with wave.open(raw, "wb") as writer:
        writer.setparams((channels, 2, rate, 0, "NONE", "not compressed"))
        writer.writeframes(struct.pack("<" + "h" * (channels * len(frames)),
                                       *(v for frame in frames for v in frame)))
    return raw.getvalue()


def check(cli, work):
    flow, source, bundle = HERE / "flow.loom", work / "input.json", work / "compiled.json"
    def run(*args, reject=False):
        r = subprocess.run([cli, *args], capture_output=True, timeout=10)
        if reject:
            if r.returncode != 1 or r.stdout or json.loads(r.stderr)["code"] != "invalid_input":
                raise SystemExit("Expected whole WAV refusal")
        elif r.returncode or r.stderr:
            raise SystemExit("Unexpected stock WAV failure")
        return r.stdout
    def inputs(audio, start, end):
        source.write_text(json.dumps({"data": b64encode(audio).decode("ascii"),
                                      "start_frame": start, "end_frame": end}))
    bundle.write_bytes(run("compile-text", flow))
    for channels, samples in SAMPLES.items():
        rate = 48000 if channels == 2 else 8000
        original = pcm(samples, channels, rate)
        inputs(original, 1, 4)
        raw = run("run-text", flow, "--input", source)
        if raw != run("run", bundle, "--input", source):
            raise SystemExit("WAV text/portable parity differs")
        result = json.loads(raw)
        common = {"rate_hz": rate, "channels": channels, "bits_per_sample": 16}
        if result["source"] != {**common, "frames": 5} or result["excerpt"] != {**common, "frames": 3}:
            raise SystemExit("Exact WAV metadata differs")
        clip = b64decode(result["clip_base64"], validate=True)
        if clip != pcm(samples[1:4], channels, rate):
            raise SystemExit("Clip differs from independent WAV byte producer")
        with wave.open(BytesIO(clip), "rb") as reader:
            params = reader.getparams()
            checked = struct.unpack("<" + "h" * (3 * channels), reader.readframes(3))
            if params[:4] != (channels, 2, rate, 3) or checked != tuple(v for row in samples[1:4] for v in row):
                raise SystemExit("Independent WAV consumer got different signed samples")
        for audio, lo, hi in ((original, 4, 6), (original[:-2], 1, 4), (original + b"JUNK", 1, 4)):
            inputs(audio, lo, hi)
            run("run-text", flow, "--input", source, reject=True)


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py /absolute/path/to/atomloom")
    with TemporaryDirectory(prefix="atomloom-pcm16-") as tmp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(tmp))
    print("PCM16 excerpt: stock mono/stereo bytes equal Python wave, signed samples and refusals exact.")
