"""Verify ordinary local CLI parity for both saved Sitemap forms."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

ROOT = Path(__file__).resolve().parent
CLI = Path(sys.argv[1]).resolve()
SOURCE, PORTABLE = ROOT / "flow.loom", ROOT / "flow.loom.json"


def run(*args, invalid=False):
    result = subprocess.run([CLI, *args], capture_output=True, timeout=10, check=False)
    if invalid:
        assert result.returncode != 0 and not result.stdout, result
        assert json.loads(result.stderr)["code"] == "invalid_input", result
        assert b"not-for-diagnostics" not in result.stderr, result
        return
    assert result.returncode == 0 and not result.stderr, result
    return result.stdout


assert run("compile-text", SOURCE) == PORTABLE.read_bytes()
for key in ("urlset", "index"):
    path = ROOT / f"input-{key}.json"
    text = run("run-text", SOURCE, "--input", path)
    assert text == run("run", PORTABLE, "--input", path)
    expected = json.loads((ROOT / f"expected-{key}.json").read_bytes())
    assert json.loads(text) == expected
    assert expected["count"] == 2 and len(expected["entries"]) == 2
with tempfile.TemporaryDirectory(prefix="atomloom-saved-sitemap-") as temp:
    bad = Path(temp) / "sample.json"
    fixture = json.loads((ROOT / "input-urlset.json").read_bytes())
    origin = fixture["origin"]
    for mutated in (
        fixture["document"].replace(origin + "/notes/faq", "https://foreign.example.test/not-for-diagnostics"),
        fixture["document"].replace("</urlset>", "<unknown>not-for-diagnostics</unknown></urlset>"),
    ):
        bad.write_text(json.dumps(dict(fixture,document=mutated)), encoding="utf-8")
        run("run-text", SOURCE, "--input", bad, invalid=True)
        run("run", PORTABLE, "--input", bad, invalid=True)
print("Saved Sitemap: URL set and index kept distinct; exact order, date hints, escaped loc, and both CLI formats agree.")
