"""Check exact SCAN through an installed SDK and a pinned native stock CLI."""
import argparse
import importlib.metadata
import json
from pathlib import Path
import platform
import re
import runpy
import shutil
import subprocess
import tempfile

ROOT = Path(__file__).resolve().parents[1]
NATIVE = runpy.run_path(str(ROOT / "scripts/check-native-workbench.py"))
CheckFailure = NATIVE["CheckFailure"]
EXPECTED = {"balances": [9007199254740998, 9007199254740996, 9007199254741000]}


def check(binary, expect_os, pin):
    os_name = platform.system().lower()
    arch = NATIVE["ARCH"].get(platform.machine().lower())
    if os_name != expect_os or arch is None:
        raise CheckFailure("native runner platform does not match --expect-os")
    if not re.fullmatch(r"[0-9a-f]{64}", pin):
        raise CheckFailure("expected a reviewed lowercase SHA-256 binary pin")
    binary = binary.resolve(strict=True)
    fingerprint = NATIVE["fingerprint"]
    if fingerprint(binary, os_name, arch) != pin:
        raise CheckFailure("local binary did not match the reviewed pin")

    import atomloom

    sdk = importlib.metadata.distribution("atomloom")
    if Path(atomloom.__file__).resolve() != Path(sdk.locate_file("atomloom/__init__.py")).resolve():
        raise CheckFailure("AtomLoom SDK must be installed, not imported from a checkout")

    def exact(value):
        return value == EXPECTED and all(type(n) is int for n in value["balances"])

    with tempfile.TemporaryDirectory(prefix="atomloom-native-sdk-") as work:
        folder = Path(work) / "AtomLoom тест"
        folder.mkdir()
        cli = folder / ("атом loom.exe" if os_name == "windows" else "атом loom")
        shutil.copy2(binary, cli)
        if fingerprint(cli, os_name, arch) != pin:
            raise CheckFailure("staged CLI did not match the reviewed pin")
        flow, inputs, portable = (folder / name for name in ("формула scan.loom", "вход scan.json", "пакет scan.json"))
        shutil.copyfile(ROOT / "examples/pure-scan/stocktake.loom", flow)
        body = {"initial": 9007199254740993, "rows": [{"amount": 5}, {"amount": -2}, {"amount": 4}]}
        inputs.write_text(json.dumps(body), encoding="utf-8")

        def command(*args):
            result = subprocess.run([cli, *args], cwd=folder, stdin=subprocess.DEVNULL,
                                    capture_output=True, timeout=15)
            if result.returncode or result.stderr or not 0 < len(result.stdout) <= 65536:
                raise CheckFailure("native SCAN command did not return clean bounded output")
            return result.stdout

        if not exact(json.loads(command("run-text", flow, "--input", inputs))):
            raise CheckFailure("direct SCAN result lost exact integer steps")
        portable.write_bytes(command("compile-text", flow))
        # The installed SDK must launch the copied binary from the Unicode path.
        response = atomloom.Engine(cli, timeout=15).run(portable, body)
        if not exact(response):
            raise CheckFailure("installed SDK result lost exact integer steps")
        if fingerprint(cli, os_name, arch) != pin:
            raise CheckFailure("staged CLI changed during verification")

    return {"schema": 1, "target": f"{os_name}/{arch}", "binary_sha256": pin,
            "sdk_version": sdk.version, "direct_scan": True, "installed_sdk_scan": True,
            "unicode_space_paths": True, "exact_int64_results": 3}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path, help="trusted native CLI executable")
    parser.add_argument("--expect-os", required=True, choices=sorted(NATIVE["OPERATING_SYSTEMS"]))
    parser.add_argument("--binary-sha256", required=True)
    args = parser.parse_args()
    try:
        receipt = check(args.cli, args.expect_os, args.binary_sha256)
    except CheckFailure as exc:
        parser.exit(1, f"FAIL: {exc}\n")
    except (ImportError, TypeError, ValueError, OSError, subprocess.SubprocessError, RuntimeError):
        parser.exit(1, "FAIL: local executable, SDK or SCAN result could not be verified\n")
    print(json.dumps(receipt, separators=(",", ":")))


if __name__ == "__main__":
    main()
