"""Generate two synthetic INI snapshots independently and compare redacted counts."""
import configparser
import io
import json
from pathlib import Path
import subprocess
import sys
import tempfile


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def emit(groups):
    p = configparser.ConfigParser(interpolation=None, strict=True, delimiters=("=",))
    p.optionxform = str
    p.read_dict(groups)
    source = io.StringIO()
    p.write(source, space_around_delimiters=True)
    return source.getvalue()


def main():
    require(len(sys.argv) == 2, "usage: check.py /absolute/path/to/atomloom")
    binary = Path(sys.argv[1]).resolve(strict=True)
    formula = Path(__file__).resolve().with_name("flow.loom")
    portable = formula.with_suffix(".loom.json")
    before = emit({"Display": {"Code": "00042", "Empty": "", "Removed": "",
                               "Token": "Дом # suffix = 100% ; literal", "Enabled": "false"},
                   "Report": {"Code": "00042", "code": "42"}})
    after = emit({"Report": {"Added": "", "Code": "00042"},
                  "Display": {"Enabled": "false", "Token": "Дом # suffix = 100% ; literal",
                              "Empty": "false", "Code": "42"},
                  "Extra": {"Enabled": "false"}}).replace("\n", "\r\n")
    with tempfile.TemporaryDirectory(prefix="atomloom-ini-snapshot-proof-") as d:
        inputs = Path(d, "inputs.json")

        def native(*args):
            return subprocess.run([binary, *args], cwd=d, stdin=subprocess.DEVNULL,
                                  capture_output=True, timeout=15, check=False)

        compiled = native("compile-text", formula)
        require(compiled.returncode == 0 and not compiled.stderr
                and json.loads(compiled.stdout) == json.loads(portable.read_bytes()),
                "Portable formula does not match Loom")

        def check(a, b, expected):
            inputs.write_text(json.dumps({"before_text": a, "after_text": b}, ensure_ascii=False),
                              encoding="utf-8")
            for argv in (("run-text", formula), ("run", portable)):
                r = native(*argv, "--input", inputs)
                require(r.returncode == 0 and not r.stderr and len(r.stdout) < 512,
                        "Native count-only execution failed")
                result = json.loads(r.stdout)
                require(result == expected and all(type(v) is int for v in result.values()),
                        "Wrong count or unexpected data in result")

        check(before, after, {"added": 2, "removed": 2, "changed": 2, "unchanged": 3})
        check("", emit({"Group": {"X": ""}}), {"added": 1, "removed": 0, "changed": 0, "unchanged": 0})
        check(emit({"Group": {"X": "false"}}), emit({"Group": {"X": ""}}),
              {"added": 0, "removed": 0, "changed": 1, "unchanged": 0})
        check("", "", {"added": 0, "removed": 0, "changed": 0, "unchanged": 0})

        for invalid in ("[Only]\nkey=never-echo\nkey=twice", "[Only]\nkey=never-echo\n [malformed]"):
            inputs.write_text(json.dumps({"before_text": before, "after_text": invalid}), encoding="utf-8")
            for argv in (("run-text", formula), ("run", portable)):
                r = native(*argv, "--input", inputs)
                require(r.returncode != 0 and not r.stdout and b"never-echo" not in r.stderr,
                        "Invalid source accepted or its data leaked")
    print("INI snapshot summary: added 2, removed 2, changed 2, unchanged 3 (synthetic).")


if __name__ == "__main__":
    main()
