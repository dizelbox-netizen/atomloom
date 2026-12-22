"""Offline saved-capture fixture checker; no feed retrieval."""
from datetime import timezone
from email.utils import parsedate_to_datetime
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory
from xml.etree import ElementTree as ET

HERE = Path(__file__).resolve().parent


def oracle(xml, source):
    rows = {}
    for item in ET.fromstring(xml).findall("./channel/item"):
        guid = item.findtext("guid")
        assert guid and guid not in rows
        stamp = item.findtext("pubDate")
        published = (parsedate_to_datetime(stamp).astimezone(timezone.utc)
                     .strftime("%Y-%m-%dT%H:%M:%SZ")) if stamp else ""
        rows[guid] = dict(source=source, id=guid, title=item.findtext("title", ""),
                          url=item.findtext("link", ""), text="", published=published)
    return rows


def check(binary, scratch):
    flow = HERE / "flow.loom"
    sample_path = HERE / "input.json"
    data = json.loads(sample_path.read_bytes())
    a, b = (oracle(data[key], data["source"]) for key in ("before_xml", "after_xml"))
    assert a["same"] == b["same"]
    assert a["retained"]["url"] == b["fresh"]["url"]
    expected = {"capture_differences": [
        {"id": key, "before": a.get(key), "after": b.get(key)}
        for key in ("fresh", "retained", "only-before")
    ]}

    def run(*args, denied=False):
        result = subprocess.run([binary, *args], cwd=scratch, stdin=subprocess.DEVNULL,
                                capture_output=True, timeout=12)
        if denied:
            assert result.returncode == 1 and not result.stdout
        else:
            assert result.returncode == 0 and not result.stderr, result.stderr
        return result.stdout

    raw = run("run-text", flow, "--input", sample_path)
    assert json.loads(raw) == expected
    compiled = scratch / "portable.json"
    compiled.write_bytes(run("compile-text", flow))
    assert run("run", compiled, "--input", sample_path) == raw

    def changed(xml, denied=True):
        fixture = scratch / "case.json"
        fixture.write_text(json.dumps(dict(data, before_xml=xml)), encoding="utf-8")
        return run("run-text", flow, "--input", fixture, denied=denied)

    original = data["before_xml"]
    guid = '<guid isPermaLink="false">same</guid>'
    assert original.count(guid) == 1
    changed(original.replace(guid, '<guid>retained</guid>'))
    changed(original.replace(guid, ""))
    changed(original + "<broken>")
    changed("<!DOCTYPE rss>" + original)
    changed(original.replace(guid, "<guid>" + "a" * 256 + "</guid>"), False)
    changed(original.replace(guid, "<guid>" + "a" * 257 + "</guid>"))


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: check.py TRUSTED_ATOMLOOM")
    with TemporaryDirectory(prefix="atomloom-rss-capture-") as temp:
        check(Path(sys.argv[1]).resolve(strict=True), Path(temp))
    print("RSS capture comparison: exact oracle, same-instant equality and refusals verified.")
