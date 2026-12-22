"""Exercise pinned stdin jobs against an explicit local native AtomLoom CLI."""
import argparse
import hashlib
import json
from pathlib import Path
import platform
import runpy
import subprocess
import tempfile


ROOT = Path(__file__).resolve().parents[1]
NATIVE = runpy.run_path(str(ROOT / "scripts/check-native-workbench.py"))
CheckFailure = NATIVE["CheckFailure"]

FIXTURES = {
    "max-boundary": ("c94389759000cdef4d24aaa6b790ebdc19834702757c127d9581a29b93f55ffc", "651d26a884c033f50eb4331788674c23c6b3a234d22b9a8d616c47b9f1ad9545", 2**63 - 1),
    "min-boundary": ("82444ba508441ddbfad27c962ca98c2e42adb4c73f54f1db62d21e52cd2f35f4", "9d3b48a24aa08f61653bd9f22c87ac022d0907475fd66dc3b2bcd37c85943544", -(2**63)),
}


def check(binary, expected_os):
    os_name = platform.system().lower()
    arch = NATIVE["ARCH"].get(platform.machine().lower())
    if os_name not in NATIVE["OPERATING_SYSTEMS"] or arch is None:
        raise CheckFailure("unsupported native runner host")
    if expected_os is not None and os_name != expected_os:
        raise CheckFailure("native runner operating system does not match --expect-os")
    binary = binary.resolve(strict=True)
    fingerprint = NATIVE["fingerprint"]
    binary_sha = fingerprint(binary, os_name, arch)

    with tempfile.TemporaryDirectory(prefix="atomloom-worker-") as temp:
        dir_path = Path(temp) / "Проверка исполнителя"
        dir_path.mkdir()

        def command(args, data=b""):
            return subprocess.run([binary, *args], cwd=dir_path, input=data,
                                  capture_output=True, timeout=20)

        for job, (job_pin, expected_plan, expected) in FIXTURES.items():
            fixture = ROOT / "examples" / "queued-pure-flow" / (job + ".json")
            with fixture.open("rb") as f:
                raw = f.read(65537)
            raw = raw.replace(b"\r\n", b"\n")
            if len(raw) > 65536 or hashlib.sha256(raw).hexdigest() != job_pin:
                raise CheckFailure("pinned worker job fixture changed")
            prepared = dir_path / "Задание исполнителя.json"
            prepared.write_bytes(raw)
            formula = dir_path / "Формула для проверки.json"
            formula.write_text(json.dumps(json.loads(raw)["formula"]), encoding="utf-8")
            result = command(["validate", formula])
            if result.returncode or result.stderr:
                raise CheckFailure("independent native plan validation failed")
            plan_pin = json.loads(result.stdout)["hash"]
            if not isinstance(plan_pin, str) or len(plan_pin) != 64 or any(c not in "0123456789abcdef" for c in plan_pin):
                raise CheckFailure("invalid compiled plan hash")
            if plan_pin != expected_plan:
                raise CheckFailure("compiled worker plan differs from the frozen fixture pin")
            snapshot = {p.name: p.read_bytes() for p in dir_path.iterdir()}
            args = ["worker-run-job", "--sha256", job_pin, "--expect-plan", plan_pin]
            run = command(args, prepared.read_bytes())
            if run.returncode or run.stderr:
                raise CheckFailure("native pinned worker did not complete")
            receipt = json.loads(run.stdout)
            golden = {"job": job, "sha256": job_pin, "plan_sha256": plan_pin, "outputs": {"result": expected}}
            if receipt != golden or type(receipt["outputs"]["result"]) is not int:
                raise CheckFailure("native worker lost the exact signed int64 result")
            stale = "0" * 64 if plan_pin != "0" * 64 else "1" * 64
            for bad in (command(args, raw + b" "), command([*args[:-1], stale], raw)):
                if bad.returncode != 1 or bad.stdout or json.loads(bad.stderr).get("code") != "conflict":
                    raise CheckFailure("native worker accepted a stale pin or emitted output")
            if {p.name: p.read_bytes() for p in dir_path.iterdir()} != snapshot:
                raise CheckFailure("native worker modified its caller directory")
    if fingerprint(binary, os_name, arch) != binary_sha:
        raise CheckFailure("native CLI binary changed during check")
    return {"schema": 1, "target": f"{os_name}/{arch}", "binary_sha256": binary_sha,
            "exact_int64_jobs": len(FIXTURES), "stale_pins_rejected": True,
            "caller_directory_unchanged": True}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path, help="trusted existing native executable")
    parser.add_argument("--expect-os", choices=["darwin", "linux", "windows"])
    args = parser.parse_args()
    try:
        receipt = check(args.cli, args.expect_os)
    except CheckFailure as err:
        parser.exit(1, f"FAIL: {err}\n")
    except (OSError, ValueError, KeyError, TypeError, subprocess.SubprocessError):
        parser.exit(1, "FAIL: local executable, fixture, or worker response could not be verified\n")
    print(json.dumps(receipt, separators=(",", ":")))


if __name__ == "__main__":
    main()
