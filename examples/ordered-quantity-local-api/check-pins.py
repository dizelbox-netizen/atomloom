import hashlib
import json
import subprocess
import sys
from pathlib import Path
from tempfile import TemporaryDirectory


def sha(raw):
    return hashlib.sha256(raw).hexdigest()


def main(binary, fixture):
    source, reviewed_lock = ((fixture / f).read_bytes() for f in ("app.json", "app.lock.json"))
    with TemporaryDirectory(prefix="atomloom-pinned-app-check-") as tmp:
        root = Path(tmp)
        (root / "app.json").write_bytes(source)
        (root / "prior.json").write_bytes(reviewed_lock)
        (root / "edited.json").write_bytes(source + b"\n")
        (root / "bad.json").write_bytes(b"not json")
        pin, lock_pin = sha(source), sha(reviewed_lock)

        def call(*args):
            return subprocess.run([str(binary), *args], cwd=root, env={"HOME": tmp, "PATH": "/usr/bin:/bin"},
                                  stdin=subprocess.DEVNULL, capture_output=True, timeout=10)

        def success(*args):
            result = call(*args)
            assert result.returncode == 0 and not result.stderr, result.stderr
            return result.stdout

        def reject(code, *args):
            result = call(*args)
            assert result.returncode != 0 and result.stdout == b""
            assert json.loads(result.stderr)["code"] == code

        build = ("app-lock", "app.json")
        verify = ("verify-app-lock", "app.json", "--lock", "prior.json")
        flags = ("--expect-manifest", pin, "--expect-lock", lock_pin)
        raw = success(*build, *flags[:2])
        assert raw == success(*build) == reviewed_lock
        assert json.loads(raw)["manifest_sha256"] == pin
        assert json.loads(raw)["routes"][0]["path"] == "/api/run"
        assert json.loads(success(*verify, *flags)) == json.loads(success(*verify)) == {
            "status": "unchanged", "changed": [],
        }
        assert json.loads(success("verify-app-lock", "edited.json", "--lock", "prior.json",
                                  "--expect-manifest", sha(source + b"\n"), *flags[2:])) == {
            "status": "changed", "changed": ["manifest"],
        }
        reject("conflict", *build, "--expect-manifest", "0" * 64, "--pinned-pack", "missing.pack", "1" * 64)
        reject("conflict", "app-lock", "bad.json", *flags[:2])
        reject("conflict", "verify-app-lock", "missing.json", "--lock", "bad.json", *flags)
        reject("invalid_input", "verify-app-lock", "missing.json", "--lock", "absent.json", *flags[:2])
        reject("invalid_input", "verify-app-lock", "missing.json", "--lock", "absent.json", *flags[2:])
        print(f"manifest={pin}\nlock={lock_pin}\nexact parity; unchanged & manifest-only changed; 5 zero-output refusals")


if __name__ == "__main__":
    main(*(Path(value).resolve(strict=True) for value in sys.argv[1:]))
