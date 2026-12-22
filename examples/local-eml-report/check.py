"""Verify an offline MIME artifact against installed Python's standard parser."""
from email import policy
from email.parser import BytesParser
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

HERE = Path(__file__).resolve().parent

def native(cli, *args, error=None):
    r = subprocess.run([cli, *args], capture_output=True, timeout=10)
    if error:
        if r.returncode != 1 or r.stdout or json.loads(r.stderr)["code"] != error:
            raise SystemExit("Expected local report refusal")
    elif r.returncode or r.stderr:
        raise SystemExit("Unexpected native MIME report failure")
    return r.stdout

def run(cli, source):
    return native(cli, "run-text", HERE / "flow.loom", "--input", source)

def inspect(wire, subject, body):
    if not wire.isascii() or any(b"\r" in line or b"\n" in line or len(line) > 76
                                 for line in wire.split(b"\r\n")):
        raise SystemExit("Noncanonical ASCII/CRLF physical lines")
    parsed = BytesParser(policy=policy.default).parsebytes(wire)
    canonical = body.encode("utf-8").replace(b"\n", b"\r\n")
    payload = parsed.get_payload(decode=True)
    if (parsed.defects or list(parsed.keys()) != [
        "Subject", "MIME-Version", "Content-Type", "Content-Transfer-Encoding"
    ] or str(parsed["Subject"]) != subject or parsed.get_content_type() != "text/plain"
        or parsed.get_content_charset() != "utf-8" or payload != canonical
        or payload.replace(b"\r\n", b"\n") != body.encode("utf-8")):
        raise SystemExit("Independent parser did not recover exactly one approved report")

def check(cli, work):
    fixture = HERE / "input.json"
    demo = json.loads(fixture.read_bytes())
    stock = run(cli, fixture)
    result = json.loads(stock)
    wire = result["eml"].encode("ascii")
    if result["media"] != {"media_type": "text/plain"} or result["body_roundtrip_exact"] is not True:
        raise SystemExit("Stock MIME reinspection differs")
    if b"\r\n =?" not in wire or "=?UTF-8?B?QUJD?=" not in demo["subject"]:
        raise SystemExit("Folding or encoded-word-look fixture absent")
    inspect(wire, demo["subject"], demo["body"])
    compiled = work / "bundle.json"
    compiled.write_bytes(native(cli, "compile-text", HERE / "flow.loom"))
    if native(cli, "run", compiled, "--input", fixture) != stock or run(cli, fixture) != stock:
        raise SystemExit("Portable or repeated bytes differ")
    alt = work / "alternate.json"
    for body in ("", "\n\n", "ends with no newline\t ", "  leading\ntrailing\n\n"):
        sample = {**demo, "body": body}
        alt.write_text(json.dumps(sample))
        message = json.loads(run(cli, alt))
        inspect(message["eml"].encode("ascii"), demo["subject"], body)
    for fields, code in (
        ({"subject": "Ordinary\r\nBcc: not-a-field"}, "invalid_input"),
        ({"subject": "With a tab\t"}, "invalid_input"),
        ({"body": "not\r\nlogical"}, "invalid_input"),
        ({"body": "body with a control\x00"}, "invalid_input"),
        ({"body": "\n" * 32769}, "limit"),
    ):
        alt.write_text(json.dumps({**demo, **fields}))
        native(cli, "run-text", HERE / "flow.loom", "--input", alt, error=code)

if __name__ == "__main__":
    if not (len(sys.argv) == 2 or len(sys.argv) == 4 and sys.argv[2] == "--export"):
        raise SystemExit("usage: check.py CLI [--export INPUT]")
    cli = Path(sys.argv[1]).resolve(strict=True)
    if len(sys.argv) == 4:
        data = json.loads(run(cli, Path(sys.argv[3]).resolve(strict=True)))
        sys.stdout.buffer.write(data["eml"].encode("ascii"))
    else:
        with TemporaryDirectory(prefix="atomloom-report-eml-") as temp:
            check(cli, Path(temp))
        print("Local EML: independent exact subject/body, canonical CRLF, no delivery headers or effects.")
