"""Use the same exact synthetic job bundle on a trusted native worker CLI."""
from hashlib import sha256
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
fixtures = Path(__file__).resolve().parents[1] / "queued-pure-flow"
approved = {
    "max-boundary": (
        "c94389759000cdef4d24aaa6b790ebdc19834702757c127d9581a29b93f55ffc",
        "651d26a884c033f50eb4331788674c23c6b3a234d22b9a8d616c47b9f1ad9545", (1 << 63) - 1,
    ),
    "min-boundary": (
        "82444ba508441ddbfad27c962ca98c2e42adb4c73f54f1db62d21e52cd2f35f4",
        "9d3b48a24aa08f61653bd9f22c87ac022d0907475fd66dc3b2bcd37c85943544", -(1 << 63),
    ),
}

with tempfile.TemporaryDirectory(prefix="atomloom-portable-job-") as tmp:
    cwd = Path(tmp) / "Проверка задания"
    cwd.mkdir()

    def call(body, pin, plan, *, reject=None):
        r = subprocess.run([cli, "worker-run-job", "--sha256", pin, "--expect-plan", plan],
                           input=body, cwd=cwd, capture_output=True, timeout=25)
        assert not list(cwd.iterdir()), "pure worker made a persistent file in its working directory"
        if reject is not None:
            assert r.returncode == 1 and not r.stdout, r
            assert json.loads(r.stderr)["code"] == reject, r.stderr
            return None
        assert r.returncode == 0 and not r.stderr, r.stderr
        return json.loads(r.stdout)

    for name, (pin, plan, result) in approved.items():
        # Git on Windows may convert LF; submit the reviewed LF bytes.
        raw = (fixtures / f"{name}.json").read_bytes().replace(b"\r\n", b"\n")
        assert sha256(raw).hexdigest() == pin
        assert call(raw, pin, plan) == {"job": name, "sha256": pin, "plan_sha256": plan, "outputs": {"result": result}}
        call(raw + b" ", pin, plan, reject="conflict")
        call(raw, pin, "0" * 64, reject="conflict")

print("Pinned local Worker: independently reviewed job and plan pins, both exact int64 boundaries, changed bytes and plan refused.")
