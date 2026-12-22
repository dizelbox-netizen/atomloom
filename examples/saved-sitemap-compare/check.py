"""Synthetic saved XML only; never dereference a loc."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile

cli = Path(sys.argv[1]).resolve(strict=True)
here = Path(__file__).resolve().parent


def run(*args, error=False):
    result = subprocess.run([cli,*args],capture_output=True,timeout=15)
    if error:
        assert result.returncode == 1 and result.stdout == b"", result
        assert json.loads(result.stderr)["code"] == "invalid_input", result.stderr
    else:
        assert result.returncode == 0 and not result.stderr, result.stderr
        return result.stdout


before = (here/"before.xml").read_text()
after = (here/"after.xml").read_text()
input_doc = {"before_xml":before,"after_xml":after,
             "before_origin":"https://archive.test","after_origin":"https://archive.test"}
expected = json.loads((here/"expected.json").read_bytes())
with tempfile.TemporaryDirectory(prefix="atomloom-saved-sitemap-") as temp:
    d=Path(temp)
    text=here/"flow.loom"
    portable=d/"formula.json"
    portable.write_bytes(run("compile-text",text))
    assert run("contract-text",text)==run("contract",portable)
    args=d/"sample.json"

    def both(value,error=False):
        args.write_text(json.dumps(value))
        a=run("run-text",text,"--input",args,error=error)
        b=run("run",portable,"--input",args,error=error)
        assert a==b
        return None if error else json.loads(a)
    assert both(input_doc)==expected
    both({**input_doc,"after_origin":"https://other.test"}, True)
    index_after='<sitemapindex xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><sitemap><loc>https://archive.test/a.xml</loc></sitemap></sitemapindex>'
    both({**input_doc,"after_xml":index_after}, True)
    assert both({**input_doc,"before_xml":index_after,"after_xml":index_after}) == {
        "added":[],"absent_from_later_capture":[],"lastmod_hint_changes":[]}
    both({**input_doc,"after_xml":after.replace("https://archive.test/new-z","https://other.test/new-z")}, True)
print("Saved Sitemap comparison: exact ordered lexical adds/absences, hint disappearance, origin/kind refusals; text/portable parity.")
