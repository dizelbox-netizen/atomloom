"""Run one pinned synthetic workbench fixture with a trusted native CLI."""
import argparse
import hashlib
import json
from pathlib import Path
import platform
import struct
import subprocess
import sys
import tempfile


OPERATING_SYSTEMS = {"darwin", "linux", "windows"}
ARCH = {"aarch64": "arm64", "arm64": "arm64", "amd64": "amd64", "x86_64": "amd64"}
FIXTURE = {
    "flow.loom.json": "4864ad020e7ddc1017ffa8f08abda2fdc4b845033ad49f2fa28005ea134c9b68",
    "input.json": "bcea0dd1bfe2bf582c5b33764aa1ebb57125bdc0ddffcd9f3bd491caaff8d390",
    "expected.json": "996bbb25cbbe0f31c95367f2ba564343747e3cfce7a2cf5c8caf4935479e7a1d",
}


class CheckFailure(Exception):
    pass


def fingerprint(binary, os_name, arch):
    if not binary.is_file():
        raise CheckFailure("expected an existing local CLI regular file")
    with binary.open("rb") as handle:
        header = handle.read(64 * 1024)
        if os_name == "windows":
            pe = int.from_bytes(header[60:64], "little") if len(header) >= 64 else 0
            valid = (header[:2] == b"MZ" and 64 <= pe <= len(header) - 26
                     and header[pe:pe + 4] == b"PE\0\0"
                     and struct.unpack_from("<H", header, pe + 4)[0] == {"amd64": 0x8664, "arm64": 0xAA64}[arch]
                     and struct.unpack_from("<H", header, pe + 24)[0] == 0x20B
                     and struct.unpack_from("<H", header, pe + 22)[0] & 0x2002 == 2)
        elif os_name == "darwin":
            valid = (len(header) >= 32 and header[:4] == b"\xcf\xfa\xed\xfe"
                     and struct.unpack_from("<I", header, 4)[0] == {"amd64": 0x1000007, "arm64": 0x100000C}[arch]
                     and struct.unpack_from("<I", header, 12)[0] == 2)
        else:
            valid = (len(header) >= 64 and header[:7] == b"\x7fELF\x02\x01\x01"
                     and struct.unpack_from("<H", header, 16)[0] in (2, 3)
                     and struct.unpack_from("<H", header, 18)[0] == {"amd64": 62, "arm64": 183}[arch])
        if not valid:
            raise CheckFailure("CLI executable format or architecture does not match the native runner")
        digest = hashlib.sha256(header)
        for block in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(block)
        return digest.hexdigest()


def check(cli, expected_os):
    os_name = platform.system().lower()
    arch = ARCH.get(platform.machine().lower())
    if os_name not in OPERATING_SYSTEMS or arch is None:
        raise CheckFailure("unsupported native runner host")
    if expected_os is not None and expected_os != os_name:
        raise CheckFailure("native runner operating system does not match --expect-os")
    binary = cli.resolve(strict=True)
    digest = fingerprint(binary, os_name, arch)
    directory = Path(__file__).resolve().parents[1] / "examples" / "imported-workbench-plan"
    fixtures = {}
    for name, sha in FIXTURE.items():
        with (directory / name).open("rb") as handle:
            data = handle.read(65537)
        # A Windows checkout can convert source LF to CRLF.
        canonical = data.replace(b"\r\n", b"\n")
        if len(data) > 65536 or hashlib.sha256(canonical).hexdigest() != sha:
            raise CheckFailure("pinned workbench fixture changed")
        fixtures[name] = canonical

    expected = json.loads(fixtures["expected.json"])
    with tempfile.TemporaryDirectory(prefix="atomloom-native-") as temporary:
        working = Path(temporary) / "Проверка плана"
        working.mkdir()
        formula = working / "Схема работ.loom.json"
        source = working / "Данные работ.json"
        formula.write_bytes(fixtures["flow.loom.json"])
        source.write_bytes(fixtures["input.json"])
        run = subprocess.run([binary, "run", formula, "--input", source], cwd=working,
                             stdin=subprocess.DEVNULL, capture_output=True, timeout=20)
        if run.returncode or run.stderr or len(run.stdout) > 65536:
            raise CheckFailure("native workbench CLI did not return a clean bounded result")
        observed = json.loads(run.stdout)
        # Python plain equality also equates ints, floats and booleans.
        if (json.dumps(observed, sort_keys=True) != json.dumps(expected, sort_keys=True)
                or observed["critical"]["duration"] != 14 or len(observed["ready"]) != 4):
            raise CheckFailure("native workbench result did not match the complete exact golden")
    if fingerprint(binary, os_name, arch) != digest:
        raise CheckFailure("CLI binary changed during the native check")
    return {
        "schema": 1,
        "target": f"{os_name}/{arch}",
        "binary_sha256": digest,
        "fixture": "imported-workbench-plan",
        "full_golden_match": True,
        "unicode_space_path": True,
        "critical_duration": 14,
        "ready_waves": 4,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path, help="trusted existing native executable")
    parser.add_argument("--expect-os", choices=sorted(OPERATING_SYSTEMS))
    args = parser.parse_args()
    try:
        receipt = check(args.cli, args.expect_os)
    except CheckFailure as error:
        parser.exit(1, f"FAIL: {error}\n")
    except (OSError, ValueError, subprocess.SubprocessError):
        parser.exit(1, "FAIL: local executable, fixture, or result could not be verified\n")
    print(json.dumps(receipt, separators=(",", ":")))


if __name__ == "__main__":
    main()
