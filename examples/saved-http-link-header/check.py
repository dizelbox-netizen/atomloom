"""Verify saved Link field selection through both ordinary offline CLI formats."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve()
SOURCE, PORTABLE = ROOT / "flow.loom", ROOT / "flow.loom.json"


def run(*args, code=None):
    result = subprocess.run([CLI, *args], capture_output=True, timeout=10, check=False)
    if code is not None:
        assert result.returncode != 0 and not result.stdout, result
        assert json.loads(result.stderr)["code"] == code, result
        assert b"not-for-diagnostics" not in result.stderr, result
        return
    assert result.returncode == 0 and not result.stderr, result
    return result.stdout


assert run("compile-text", SOURCE) == PORTABLE.read_bytes()
sample = ROOT / "input.json"
got = run("run-text", SOURCE, "--input", sample)
assert got == run("run", PORTABLE, "--input", sample)
expected = json.loads((ROOT / "expected.json").read_bytes())
assert json.loads(got) == expected
assert expected["selected"][0]["href"] == "/api/items?cursor=alpha,beta"
assert expected["selected"][0]["title"] == 'See "next", part; 2'
assert expected["selected"][0]["relations"] == ["next", "alternate"]
assert len(expected["links"]) == 3 and expected["selected_count"] == 1
with tempfile.TemporaryDirectory(prefix="atomloom-saved-link-header-") as temp:
    f = Path(temp) / "input.json"
    prefix = "</not-for-diagnostics>; rel=prev, "
    for raw, code in (
        (prefix + '</x>; rel=next; anchor="/alternate-context"', "invalid_input"),
        (prefix + "</x>; rel=next; rev=prev", "invalid_input"),
        (prefix + '</x>; rel="NEXT next"', "invalid_input"),
        (prefix + "</x>; rel=next; title=\"" + "x" * 513 + "\"", "limit"),
    ):
        f.write_text(json.dumps({"captured_link": raw, "selected_relation": "next"}), encoding="utf-8")
        run("run-text", SOURCE, "--input", f, code=code)
        run("run", PORTABLE, "--input", f, code=code)
print("Saved HTTP Link: exact relative href, quoted framing, ordered aliases and selection; both CLI formats agree.")
