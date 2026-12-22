"""Run the self-contained macOS arm64 development verification pilot."""
import argparse
from hashlib import sha256
import io
import json
from pathlib import Path
import platform
import re
import stat
import struct
import subprocess
import sys
import tempfile
import zipfile

FIXTURES = {
    "scripts/check-native-workbench.py": "47c6716bb5667d4bf94d3ab909186097c75913038c3ee1f6e2b00ce0ba044ca5",
    "scripts/check-native-worker.py": "fe797a51bb068f5fd388540fae3d916709779e095573eff7df629f734113c892",
    "examples/imported-workbench-plan/flow.loom.json": "4864ad020e7ddc1017ffa8f08abda2fdc4b845033ad49f2fa28005ea134c9b68",
    "examples/imported-workbench-plan/input.json": "bcea0dd1bfe2bf582c5b33764aa1ebb57125bdc0ddffcd9f3bd491caaff8d390",
    "examples/imported-workbench-plan/expected.json": "996bbb25cbbe0f31c95367f2ba564343747e3cfce7a2cf5c8caf4935479e7a1d",
    "examples/queued-pure-flow/max-boundary.json": "c94389759000cdef4d24aaa6b790ebdc19834702757c127d9581a29b93f55ffc",
    "examples/queued-pure-flow/min-boundary.json": "82444ba508441ddbfad27c962ca98c2e42adb4c73f54f1db62d21e52cd2f35f4",
}
HELP = b"""AtomLoom unsigned development verification pilot (macOS arm64 only).
Use only when the package and its executable were already verified by the
trusted pilot harness. From this directory, with an existing Python 3:
  python3 -I scripts/check-native-workbench.py ./atomloom --expect-os darwin
  python3 -I scripts/check-native-worker.py ./atomloom --expect-os darwin
No install, network, credentials, schedules, durable jobs, or public release.
"""
MANIFEST = "manifest.json"
CLI = "atomloom"
MEMBERS = (CLI, "PILOT.txt", *FIXTURES)
ORDER = (MANIFEST, *MEMBERS)
CAPS = {MANIFEST: 4096, CLI: 32 << 20, "PILOT.txt": 4096, **{name: 64 << 10 for name in FIXTURES}}
MAX_ZIP = sum(CAPS.values()) + (16 << 10)
STAMP = (1980, 1, 1, 0, 0, 0)
TARGET = "darwin/arm64"


class Refusal(ValueError):
    pass


def require(condition):
    if not condition:
        raise Refusal("local pilot bytes or receipt did not match")


def digest(data):
    return sha256(data).hexdigest()


def read_file(path, cap):
    require(stat.S_ISREG(path.lstat().st_mode))
    with path.open("rb") as handle:
        data = handle.read(cap + 1)
    require(0 < len(data) <= cap)
    return data


def inventory(members):
    report = {"schema": 1, "profile": "development-verification", "target": TARGET,
              "members": [{"path": n, "bytes": len(members[n]), "sha256": digest(members[n])} for n in MEMBERS]}
    return json.dumps(report, sort_keys=True, separators=(",", ":")).encode("ascii") + b"\n"


def mode(name):
    return stat.S_IFREG | (0o755 if name == CLI else 0o644)


def assemble(members, order=ORDER, mode_for=mode):
    buffer = io.BytesIO()
    with zipfile.ZipFile(buffer, "w", compression=zipfile.ZIP_STORED, allowZip64=False) as z:
        for name in order:
            info = zipfile.ZipInfo(name, STAMP)
            info.create_system = 3
            info.external_attr = mode_for(name) << 16
            z.writestr(info, members[name])
    return buffer.getvalue()


def verify(raw, archive_pin, cli_pin):
    require(22 <= len(raw) <= MAX_ZIP and digest(raw) == archive_pin)
    # No ZIP comments, split archives, ZIP64 or large central directories.
    sig, disk, cd_disk, disk_n, total_n, cd_bytes, cd_start, comment = struct.unpack("<4s4H2LH", raw[-22:])
    require(sig == b"PK\x05\x06" and disk == cd_disk == comment == 0
            and disk_n == total_n == len(ORDER)
            and 0 < cd_bytes <= 4096 and cd_start + cd_bytes == len(raw) - 22)
    with zipfile.ZipFile(io.BytesIO(raw)) as z:
        entries = z.infolist()
        require(tuple(i.orig_filename for i in entries) == ORDER)
        for i in entries:
            require(i.filename == i.orig_filename and i.compress_type == zipfile.ZIP_STORED
                    and i.compress_size == i.file_size and 0 < i.file_size <= CAPS[i.filename]
                    and i.create_system == 3 and i.external_attr == mode(i.filename) << 16
                    and i.date_time == STAMP and i.flag_bits == 0 and not i.extra and not i.comment)
        # Read only the exact reviewed names; never call extract/extractall.
        members = {name: z.read(name) for name in ORDER}
    require(members[MANIFEST] == inventory(members))
    require(digest(members[CLI]) == cli_pin and members["PILOT.txt"] == HELP)
    require(all(digest(members[n]) == pin for n, pin in FIXTURES.items()))
    require(assemble(members) == raw)
    return members


def consume(members, cli_pin, root):
    for name in ORDER:
        path = root / name
        path.parent.mkdir(parents=True, exist_ok=True)
        with path.open("xb") as handle:
            handle.write(members[name])
        path.chmod(mode(name) & 0o777)
    for kind, check, timeout in (
            ("workbench", {"full_golden_match": True, "critical_duration": 14, "ready_waves": 4}, 30),
            ("worker", {"exact_int64_jobs": 2, "stale_pins_rejected": True, "caller_directory_unchanged": True}, 50)):
        p = subprocess.run([sys.executable, "-I", "-B", root / f"scripts/check-native-{kind}.py",
                            root / CLI, "--expect-os", "darwin"], cwd=root, stdin=subprocess.DEVNULL,
                           capture_output=True, timeout=timeout)
        require(p.returncode == 0 and not p.stderr and 0 < len(p.stdout) <= 4096)
        got = json.loads(p.stdout)
        require(type(got) is dict and got.get("target") == TARGET and got.get("binary_sha256") == cli_pin)
        require(all(type(got.get(k)) is type(v) and got.get(k) == v for k, v in check.items()))


def pilot(binary, cli_pin):
    require(platform.system() == "Darwin" and platform.machine() == "arm64")
    repo = Path(__file__).resolve().parents[1]
    members = {CLI: read_file(binary, CAPS[CLI]), "PILOT.txt": HELP}
    require(digest(members[CLI]) == cli_pin)
    require(len(members[CLI]) >= 32 and struct.unpack_from("<III", members[CLI])[:2] == (0xFEEDFACF, 0x100000C)
            and struct.unpack_from("<I", members[CLI], 12)[0] == 2)
    for name, pin in FIXTURES.items():
        data = read_file(repo / name, CAPS[name])
        require(digest(data) == pin)
        members[name] = data
    members[MANIFEST] = inventory(members)
    good = assemble(members)
    archive_pin = digest(good)
    require(assemble(members) == good)

    # All negative fixtures are synthetic edits to our own pilot bytes.
    name = next(iter(FIXTURES))
    edited = dict(members)
    edited[name] += b"\n"
    edited[MANIFEST] = inventory(edited)
    expanded = dict(members, **{"extra.txt": b"synthetic"})
    wrong_name = dict(members, **{"PILOT-OTHER.txt": HELP})
    different_manifest = dict(members, **{MANIFEST: members[MANIFEST] + b" "})
    bad = (
        (lambda: good, "0" * 64),
        (lambda: assemble(edited), None),
        (lambda: assemble(different_manifest), None),
        (lambda: assemble(expanded, (*ORDER, "extra.txt")), None),
        (lambda: assemble(members, tuple(reversed(ORDER))), None),
        (lambda: assemble(wrong_name, tuple("PILOT-OTHER.txt" if n == "PILOT.txt" else n for n in ORDER)), None),
        (lambda: assemble(members, mode_for=lambda n: stat.S_IFLNK | 0o777 if n == "PILOT.txt" else mode(n)), None),
    )
    for build_bad, pin in bad:
        raw = build_bad()
        try:
            verify(raw, pin or digest(raw), cli_pin)
        except Refusal:
            del raw
            continue
        raise Refusal("invalid synthetic pilot was accepted")

    with tempfile.TemporaryDirectory(prefix="atomloom-contained-", dir="/tmp") as temporary:
        root = Path(temporary).resolve()
        package = root / "development-pilot.zip"
        package.write_bytes(good)
        checked = verify(read_file(package, MAX_ZIP), archive_pin, cli_pin)
        clean = root / "Проверка AtomLoom"
        consume(checked, cli_pin, clean)
    return {"schema": 1, "profile": "development-verification", "target": TARGET, "archive_sha256": archive_pin,
            "binary_sha256": cli_pin, "archive_bytes": len(good), "members": len(ORDER),
            "deterministic_assembly": True, "synthetic_refusals": len(bad), "native_workbench": True,
            "native_worker_jobs": 2, "consumer_outside_checkout": True, "retained_archive": False}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path, help="explicitly trusted already-built Mac arm64 executable")
    parser.add_argument("--binary-sha256", required=True, help="reviewed binary bytes, not a signature")
    args = parser.parse_args()
    if not re.fullmatch("[0-9a-f]{64}", args.binary_sha256):
        parser.error("expected one lower-case SHA-256")
    try:
        report = pilot(args.cli, args.binary_sha256)
    except (Refusal, OSError, ValueError, RuntimeError, struct.error, zipfile.BadZipFile, subprocess.SubprocessError):
        parser.exit(1, "FAIL: local development pilot could not be verified\n")
    print(json.dumps(report, separators=(",", ":")))


if __name__ == "__main__":
    main()
