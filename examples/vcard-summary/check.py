"""Compare synthetic vCard snapshots without returning contact values."""
import json
from pathlib import Path
import subprocess
import sys
from tempfile import TemporaryDirectory

here = Path(__file__).resolve().parent
binary = Path(sys.argv[1]).resolve(strict=True)
source = here / "flow.loom"

stable = [
    "UID;VALUE=text:sample-unchanged", "FN:Неизменный пример",
    "EMAIL;TYPE=work:stable@fixture.invalid",
]
old_changes = [
    "UID;VALUE=text:sample-changed", r"FN:Пробный\, контакт",
    "EMAIL;TYPE=work:change@fixture.invalid", "TEL:00 04",
]
new_changes = [
    "UID;VALUE=text:sample-changed", r"FN:Пробный\, контакт № 2",
    "N:Контакт;Пробный;;;", "EMAIL;TYPE=home:change@fixture.invalid", "TEL:00 05",
]
removed = ["UID;VALUE=text:sample-removed", "FN:Прошлый пример"]
added = ["UID;VALUE=text:sample-added", "FN:Новый пример"]


def text(rows, ending):
    joined = []
    for fields in rows:
        joined.extend(["BEGIN:VCARD", "VERSION:4.0", *fields, "END:VCARD"])
    return ending.join(joined + [""])


sample = dict(before_vcard=text([stable, old_changes, removed], "\r\n"),
              after_vcard=text([new_changes, added, stable], "\n"))
expected = {"summary": {"rows_added": 1, "rows_removed": 1, "rows_updated": 1, "fields": [
    {"field": field, "added": 0, "removed": 0, "changed": 1, "unchanged": 0}
    for field in ("formatted_name", "name", "emails", "phones")
]}}
forbidden = ("sample-", "fixture.invalid", "00 04", "00 05", "Пробный", "Неизменный")

with TemporaryDirectory(prefix="atomloom-vcard-summary-") as work:
    root = Path(work)
    portable, inputs = root / "flow.json", root / "inputs.json"
    portable.write_bytes(subprocess.check_output([binary, "compile-text", source], timeout=15))
    commands = [([binary, "run-text", source, "--input", inputs]),
                ([binary, "run", portable, "--input", inputs])]

    def verify(data, good):
        inputs.write_text(json.dumps(data, ensure_ascii=False), encoding="utf-8")
        outputs = [subprocess.run(cmd, capture_output=True, timeout=15) for cmd in commands]
        for result in outputs:
            combined = (result.stdout + result.stderr).decode()
            assert not any(value in combined for value in forbidden), combined
            if good:
                assert result.returncode == 0 and not result.stderr, result
                assert json.loads(result.stdout) == expected, result.stdout
            else:
                assert result.returncode == 1 and not result.stdout, result
                assert json.loads(result.stderr)["node"] == "after", result.stderr
        if good:
            assert outputs[0].stdout == outputs[1].stdout

    verify(sample, True)
    verify(dict(sample, after_vcard=text([new_changes, added, stable, stable], "\n")), False)
    injected = dict(sample, after_vcard=sample["after_vcard"].replace("TEL:00 05\n",
                   "TEL:00 05\nPHOTO:https://photo.fixture.invalid/test\n", 1))
    verify(injected, False)

print("Local vCard comparison: exact field counts, no contact values or partial error data.")
