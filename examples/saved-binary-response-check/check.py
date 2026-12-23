"""Independent raw-octet SHA-256 and exact canonical header policy oracle."""
import argparse
import base64
import hashlib
import json
from pathlib import Path
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
CAP = 256 << 10


def b64(x):
    return base64.b64encode(x).decode("ascii")


def actual(raw):
    d = hashlib.sha256(raw).digest()
    return {"bytes": len(raw), "sha256": d.hex(), "sha256_base64": b64(d)}


def expected(raw, length, field):
    a = actual(raw)
    canonical = "sha-256=:" + a["sha256_base64"] + ":"
    lm, dm = len(raw) == length, canonical == field
    return dict(actual=a, canonical_content_digest=canonical,
                length_matches=lm, digest_matches=dm, matches=lm and dm)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("cli", type=Path)
    p.add_argument("--expected-cli-sha256", required=True)
    args = p.parse_args()
    cli = args.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest() == args.expected_cli_sha256

    def invoke(*argv):
        return subprocess.run([str(cli), *map(str, argv)], capture_output=True,
                              timeout=15, check=False)

    for name in ("flow", "digest"):
        r = invoke("compile-text", HERE / (name + ".loom"))
        assert r.returncode == 0 and not r.stderr
        assert json.loads(r.stdout) == json.loads((HERE / (name + ".loom.json")).read_text())

    with tempfile.TemporaryDirectory(prefix="al-binary-digest-") as d:
        path = Path(d) / "input.json"

        def both(name, inputs, want=None, reject=False):
            path.write_text(json.dumps(inputs))
            results = [invoke("run-text", HERE / (name + ".loom"), "--input", path),
                       invoke("run", HERE / (name + ".loom.json"), "--input", path)]
            if reject:
                assert all(r.returncode != 0 and not r.stdout and
                           b"private-digest-marker" not in r.stderr for r in results)
            else:
                assert all(r.returncode == 0 and not r.stderr for r in results)
                assert results[0].stdout == results[1].stdout
                assert json.loads(results[0].stdout) == want

        literal = bytes([0, 255, 128, 1, 254, 10])
        for raw in (b"", b"abc", bytes([255]), bytes([0, 128]),
                    literal, bytes(range(256)), bytes(range(256)) * (CAP // 256)):
            both("digest", {"data": b64(raw)}, {"actual": actual(raw)})
        sample = json.loads((HERE / "input.json").read_text())
        assert base64.b64decode(sample["data"], validate=True) == literal
        field = sample["expected_content_digest"]
        golden = expected(literal, len(literal), field)
        assert golden == json.loads((HERE / "expected.json").read_text())
        both("flow", sample, golden)
        mutated = bytes([0, 255, 128, 2, 254, 10])
        both("flow", dict(sample, data=b64(mutated)), expected(mutated, len(literal), field))
        both("flow", dict(sample, expected_bytes=len(literal)+1),
             expected(literal, len(literal)+1, field))
        for invalid_field in ("", field.upper(), " " + field, field + ", x=:AAAA:"):
            both("flow", dict(sample, expected_content_digest=invalid_field),
                 expected(literal, len(literal), invalid_field))
        empty_field = "sha-256=:" + actual(b"")["sha256_base64"] + ":"
        both("flow", {"data": "", "expected_bytes": 0, "expected_content_digest": empty_field},
             expected(b"", 0, empty_field))
        for wire in ("/w", "/x==", "AID=", "_w==", "/w==\n", "/\nw==", " /w==",
                     "/w== ", "/w==\t", "/w===", "====", "private-digest-marker",
                     b64(bytes(CAP+1)), b64(bytes(CAP+2)), b64(bytes(CAP+3))):
            both("digest", {"data": wire}, reject=True)
        both("flow", dict(sample, data="private-digest-marker"), reject=True)
        both("flow", dict(sample, expected_bytes=-1), reject=True)
    print("PASS: raw-byte SHA-256 and exact canonical policy text/JSON, independent mismatches and bound refusals.")


if __name__ == "__main__":
    main()
