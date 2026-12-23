"""Exercise the editable paired-sign example with a pinned native CLI."""
import hashlib
import json
import math
from pathlib import Path
import subprocess
import sys
import tempfile

if not __debug__:
    raise SystemExit("run the acceptance check without Python optimization")
if len(sys.argv) != 4 or sys.argv[2] != "--expected-cli-sha256":
    raise SystemExit("usage: check.py /absolute/path/to/atomloom --expected-cli-sha256 SHA256")
cli = Path(sys.argv[1])
assert cli.is_absolute() and cli.is_file()
assert hashlib.sha256(cli.read_bytes()).hexdigest() == sys.argv[3]
here = Path(__file__).resolve().parent


def both(path, reject=False):
    text = subprocess.run([cli, "run-text", here / "flow.loom", "--input", path],
                          capture_output=True, timeout=12)
    encoded = subprocess.run([cli, "run", here / "flow.loom.json", "--input", path],
                             capture_output=True, timeout=12)
    if reject:
        assert text.returncode and encoded.returncode
        assert not text.stdout.strip() and not encoded.stdout.strip()
        return
    assert text.returncode == encoded.returncode == 0, (text.stderr, encoded.stderr)
    assert text.stdout == encoded.stdout
    return json.loads(text.stdout)


def expected(rows):
    greater = sum(r["right"] > r["left"] for r in rows)
    less = sum(r["right"] < r["left"] for r in rows)
    n = greater + less
    p = None
    if n:
        num = min(1 << n, 2 * sum(math.comb(n, k) for k in range(min(greater, less) + 1)))
        den = 1 << n
        gcd = math.gcd(num, den)
        p = {"numerator": str(num // gcd), "denominator": str(den // gcd)}
    return {"report": {"row_count": len(rows), "right_greater": greater,
                       "right_less": less, "ties": len(rows) - n, "non_tied": n,
                       "two_sided_probability": p}}


rows = json.loads((here / "input.json").read_text())["cases"]
assert both(here / "input.json") == expected(rows) == json.loads((here / "expected.json").read_text())
with tempfile.TemporaryDirectory(prefix="atomloom-paired-sign-") as temp:
    path = Path(temp) / "input.json"
    for altered in ([dict(r, left=r["right"], right=r["left"]) for r in rows],
                    [dict(r, right=r["left"]) for r in rows], []):
        path.write_text(json.dumps({"cases": altered}))
        assert both(path) == expected(altered)
    for invalid in (rows + [rows[0]], [dict(rows[0], right=None)],
                    [dict(rows[0], case_id=str(i)) for i in range(1025)]):
        path.write_text(json.dumps({"cases": invalid}))
        both(path, reject=True)
print("Paired sign: 4 exact outputs and 3 redacted refusals; text/JSON parity.")
