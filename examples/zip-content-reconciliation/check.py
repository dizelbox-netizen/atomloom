"""Run actual native ZIP content reconciliation against independent fixtures."""
import argparse
import base64
import copy
import hashlib
import io
import json
from pathlib import Path
import stat
import struct
import subprocess
import tempfile
import zipfile
import zlib

HERE = Path(__file__).resolve().parent


def load(name):
    return json.loads((HERE / name).read_text())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("--expected-cli-sha256", required=True)
    args = parser.parse_args()
    cli = args.cli.resolve(strict=True)
    assert hashlib.sha256(cli.read_bytes()).hexdigest() == args.expected_cli_sha256

    def command(*argv):
        return subprocess.run([str(cli), *map(str, argv)], capture_output=True, timeout=15, check=False)

    compiled = command("compile-text", HERE / "flow.loom")
    assert compiled.returncode == 0 and json.loads(compiled.stdout) == load("flow.loom.json")

    def both(path, reject=False):
        a = command("run-text", HERE / "flow.loom", "--input", path)
        b = command("run", HERE / "flow.loom.json", "--input", path)
        if reject:
            assert a.returncode != 0 and b.returncode != 0 and not a.stdout and not b.stdout, (a, b)
            return
        assert a.returncode == b.returncode == 0 and a.stdout == b.stdout, (a.stderr, b.stderr)
        return json.loads(a.stdout)

    source = load("input.json")
    # Independently load the fictional CRC-collision members using Python's
    # standard ZIP implementation. They have the same CRC and byte length,
    # but different SHA-256 of actual bytes; they are not real archive data.
    with zipfile.ZipFile(io.BytesIO(base64.b64decode(source["before"]))) as a, \
            zipfile.ZipFile(io.BytesIO(base64.b64decode(source["after"]))) as b:
        before = a.read("changed.bin")
        after = b.read("changed.bin")
    assert before != after and len(before) == len(after) == 8 and zlib.crc32(before) == zlib.crc32(after)
    assert hashlib.sha256(before).digest() != hashlib.sha256(after).digest()
    got = both(HERE / "input.json")
    assert got == load("expected.json")
    assert [r["id"] for r in got["changes"]] == ["added.bin", "changed.bin", "removed.bin"]
    assert [r["key"] for r in got["declared_metadata_changes"]] == ["added.bin", "removed.bin"]
    print("actual exact SHA content manifest detects same-size/same-CRC change missed by metadata-only diff")
    assert both(HERE / "repacked-input.json") == load("repacked-expected.json")
    print("repacked order/compression independent content manifest")

    with tempfile.TemporaryDirectory(prefix="al-zip-content-") as tmp:
        tmp = Path(tmp)
        path = tmp / "case.json"

        def reject(name, archive):
            case = copy.deepcopy(source)
            case["after"] = archive
            path.write_text(json.dumps(case))
            both(path, reject=True)
            print(name + ": rejected without result")

        raw = bytearray(base64.b64decode(source["before"]))
        with zipfile.ZipFile(io.BytesIO(raw)) as z:
            info = z.getinfo("changed.bin")
            assert info.compress_type == zipfile.ZIP_STORED
            name_len, extra_len = struct.unpack_from("<HH", raw, info.header_offset + 26)
            offset = info.header_offset + 30 + name_len + extra_len
        raw[offset] ^= 1
        corrupt = base64.b64encode(raw).decode()
        meta_loom = tmp / "metadata.loom"
        meta_loom.write_text("loom 1; formula metadata; input data:string; "
                             "let listed = archive.zip_list@1.0.0(data=$inputs.data); output rows=$steps.listed;")
        path.write_text(json.dumps({"data": corrupt}))
        listed = command("run-text", meta_loom, "--input", path)
        assert listed.returncode == 0 and len(json.loads(listed.stdout)["rows"]) == 5
        reject("corruption that metadata listing accepts", corrupt)
        reject("invalid base64", "not-a-zip")

        def small_archive(name, mode, method, data):
            buf = io.BytesIO()
            with zipfile.ZipFile(buf, "w") as z:
                hdr = zipfile.ZipInfo(name)
                hdr.create_system = 3
                hdr.external_attr = mode << 16
                hdr.compress_type = method
                z.writestr(hdr, data)
            return base64.b64encode(buf.getvalue()).decode()

        reject("symlink", small_archive("link", stat.S_IFLNK | 0o777, zipfile.ZIP_STORED, b"target"))
        reject("non-store directory", small_archive("dir/", stat.S_IFDIR | 0o755, zipfile.ZIP_DEFLATED, b""))
        reject("unsafe path", small_archive("../name", stat.S_IFREG | 0o644, zipfile.ZIP_STORED, b"a"))
        print("PASS: exact text/JSON content-based reconciliation and bounded fail-closed cases")


if __name__ == "__main__":
    main()
